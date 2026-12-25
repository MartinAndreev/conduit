package remote_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	domain "github.com/MartinAndreev/conduit/internal/remote"
)

type fakeTailscaleProbe struct {
	info domain.TailscaleInfo
}

func (f fakeTailscaleProbe) Probe(context.Context) domain.TailscaleInfo { return f.info }

type fakeCloudflareProbe struct {
	info domain.CloudflareInfo
}

func (f fakeCloudflareProbe) ProbeCloudflare(context.Context) domain.CloudflareInfo { return f.info }

type fakeCloudflaredProc struct {
	url     string
	stopped atomic.Bool
}

func (f *fakeCloudflaredProc) PublicURL() string { return f.url }
func (f *fakeCloudflaredProc) Stop(context.Context) error {
	f.stopped.Store(true)
	return nil
}

type fakeCloudflaredRunner struct {
	lastUpstream string
	lastToken    string
	lastProc     *fakeCloudflaredProc
}

func (r *fakeCloudflaredRunner) StartQuickTunnel(_ context.Context, _ string, upstreamURL string) (appremote.CloudflaredProcess, error) {
	r.lastUpstream = upstreamURL
	p := &fakeCloudflaredProc{url: "https://swift-falcon.trycloudflare.com"}
	r.lastProc = p
	return p, nil
}

func (r *fakeCloudflaredRunner) StartNamedTunnel(_ context.Context, _ string, tunnelToken, hostname string) (appremote.CloudflaredProcess, error) {
	r.lastToken = tunnelToken
	p := &fakeCloudflaredProc{url: "https://" + hostname}
	r.lastProc = p
	return p, nil
}

type fakeLANProbe struct {
	info domain.LANInfo
}

func (f fakeLANProbe) ProbeLAN(context.Context) domain.LANInfo { return f.info }

type memTunnelSecrets struct {
	token string
}

func (m *memTunnelSecrets) GetTunnelToken(context.Context) (string, error) { return m.token, nil }
func (m *memTunnelSecrets) SetTunnelToken(_ context.Context, t string) error {
	m.token = t
	return nil
}
func (m *memTunnelSecrets) DeleteTunnelToken(context.Context) error {
	m.token = ""
	return nil
}

func TestCloudflareQuickTunnelLifecycleAndKillOnDisable(t *testing.T) {
	runner := &fakeCloudflaredRunner{}
	svc := appremote.NewService(appremote.Config{
		DataDir:         t.TempDir(),
		InstanceID:      "inst-cf",
		CloudflareProbe: fakeCloudflareProbe{info: domain.CloudflareInfo{Available: true, BinaryPath: "/usr/local/bin/cloudflared", Version: "2026.1.0"}},
		CloudflaredRunner: runner,
		LANProbe:        fakeLANProbe{},
		Probe:           fakeTailscaleProbe{},
	})
	defer func() { _ = svc.Shutdown(context.Background()) }()

	enabled := true
	mode := domain.TransportCloudflare
	st, err := svc.UpdateConfig(context.Background(), appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
	})
	if err != nil {
		t.Fatalf("enable cloudflare quick tunnel: %v", err)
	}
	if !st.Running || !st.IsHTTPS || st.ActiveProvider != domain.ProviderCloudflare {
		t.Fatalf("unexpected running status: %+v", st)
	}
	if st.AccessURL != "https://swift-falcon.trycloudflare.com" || st.HTTPSURL != "https://swift-falcon.trycloudflare.com" {
		t.Fatalf("expected trycloudflare HTTPS URL, got access=%q https=%q", st.AccessURL, st.HTTPSURL)
	}
	if !strings.HasPrefix(runner.lastUpstream, "http://127.0.0.1:") {
		t.Fatalf("cloudflare upstream MUST be loopback-only, got %q", runner.lastUpstream)
	}
	if runner.lastProc == nil || runner.lastProc.stopped.Load() {
		t.Fatal("expected active cloudflared child process")
	}

	// Disabling immediately kills the cloudflared child process.
	disabled := false
	st2, err := svc.UpdateConfig(context.Background(), appremote.UpdateConfigRequest{Enabled: &disabled})
	if err != nil {
		t.Fatalf("disable cloudflare: %v", err)
	}
	if st2.Running || !runner.lastProc.stopped.Load() {
		t.Fatalf("expected cloudflared process killed on disable (running=%v stopped=%v)", st2.Running, runner.lastProc.stopped.Load())
	}
}

func TestLANRejectsWildcardAndPublicBind(t *testing.T) {
	svc := appremote.NewService(appremote.Config{
		DataDir:    t.TempDir(),
		InstanceID: "inst-lan",
		LANProbe:   fakeLANProbe{info: domain.LANInfo{Available: true, IPv4: "192.168.1.50", Addresses: []string{"192.168.1.50"}}},
		Probe:      fakeTailscaleProbe{},
	})
	defer func() { _ = svc.Shutdown(context.Background()) }()

	enabled := true
	mode := domain.TransportLAN
	wildcard := "0.0.0.0"
	if _, err := svc.UpdateConfig(context.Background(), appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
		LANBindIP: &wildcard,
	}); err == nil {
		t.Fatal("expected LAN provider to reject 0.0.0.0 wildcard bind")
	}

	publicIP := "8.8.8.8"
	if _, err := svc.UpdateConfig(context.Background(), appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
		LANBindIP: &publicIP,
	}); err == nil {
		t.Fatal("expected LAN provider to reject public IP bind")
	}
}

func TestPairEndpointEnforcesRateLimit(t *testing.T) {
	svc := appremote.NewService(appremote.Config{
		DataDir:         t.TempDir(),
		InstanceID:      "inst-rl",
		PairMaxFailures: 3,
		PairWindow:      5 * time.Minute,
		Probe:           fakeTailscaleProbe{},
		LANProbe:        fakeLANProbe{},
		CloudflareProbe: fakeCloudflareProbe{},
		APIHandler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
	})
	defer func() { _ = svc.Shutdown(context.Background()) }()

	enabled := true
	mode := domain.TransportLoopbackTest
	port := 0
	st, err := svc.UpdateConfig(context.Background(), appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
		Port:      &port,
	})
	if err != nil {
		t.Fatalf("enable loopback_test: %v", err)
	}

	pairURL := st.AccessURL + "/api/v1/remote/pair"
	for i := 0; i < 3; i++ {
		body, _ := json.Marshal(map[string]string{"token": "wrong-token"})
		resp, perr := http.Post(pairURL, "application/json", bytes.NewReader(body))
		if perr != nil {
			t.Fatalf("pair attempt %d: %v", i+1, perr)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, resp.StatusCode)
		}
	}

	// 4th attempt must hit 429 Too Many Requests with Retry-After header.
	body, _ := json.Marshal(map[string]string{"token": "wrong-token"})
	resp, err := http.Post(pairURL, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("4th pair attempt: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}
}
