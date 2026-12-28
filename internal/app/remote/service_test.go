package remote_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	domain "github.com/MartinAndreev/conduit/internal/remote"
)

type stubProbe struct {
	info domain.TailscaleInfo
}

func (p stubProbe) Probe(context.Context) domain.TailscaleInfo { return p.info }

// Verifies CON-22 security invariants:
// 1. Remote listener is disabled by default.
// 2. Unauthenticated requests to /api/v1/* are strictly rejected with 401.
// 3. Valid device pairing token authenticates mobile PWA requests & cookie sessions.
// 4. Disabling remote access immediately revokes sessions and shuts down the listener.
func TestRemoteAccessAuthPairingAndImmediateShutdownOnDisable(t *testing.T) {
	ctx := context.Background()
	localSecret := "local-daemon-internal-token"

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+localSecret {
			http.Error(w, "missing internal bearer", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"state":"running"}`))
	})
	spaHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body>Conduit Mobile PWA</body></html>`))
	})

	svc := appremote.NewService(appremote.Config{
		DataDir:        t.TempDir(),
		InstanceID:     "daemon-remote-test",
		MachineName:    "test-macbook",
		LocalAuthToken: func() string { return localSecret },
		APIHandler:     apiMux,
		SPAHandler:     spaHandler,
		Probe:          stubProbe{info: domain.TailscaleInfo{Available: true, IPv4: "100.88.1.2", DNSName: "mac.tailnet.ts.net"}},
	})
	defer func() { _ = svc.Shutdown(context.Background()) }()

	// 1. Disabled by default.
	st0 := svc.Status(ctx)
	if st0.Config.Enabled || st0.Running {
		t.Fatalf("remote access must start disabled, got %+v", st0)
	}
	if len(st0.Machines) != 1 || !st0.Machines[0].Self {
		t.Fatalf("expected Stage-2 self machine descriptor, got %+v", st0.Machines)
	}

	// 2. Enable on loopback_test transport (port 0 for ephemeral test port).
	enabled := true
	mode := domain.TransportLoopbackTest
	port := 0
	st1, err := svc.UpdateConfig(ctx, appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
		Port:      &port,
	})
	if err != nil {
		t.Fatalf("enable remote listener: %v", err)
	}
	if !st1.Running || st1.AccessURL == "" {
		t.Fatalf("expected running remote listener, got %+v", st1)
	}

	// 3. Unauthenticated request to /api/v1/health MUST fail with 401.
	resp, err := http.Get(st1.AccessURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("unauth GET health: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/v1/health status = %d, want 401", resp.StatusCode)
	}

	// Unauthenticated / still serves the PWA shell so the mobile pairing gate can render.
	pwaResp, err := http.Get(st1.AccessURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	pwaResp.Body.Close()
	if pwaResp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", pwaResp.StatusCode)
	}

	// 4. Issue a pairing token, pair via POST /api/v1/remote/pair (cookie), and call /api/v1/health.
	issued, err := svc.IssueDeviceToken(ctx, "iPhone Safari")
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if !strings.Contains(issued.PairingURL, "#pair=") {
		t.Fatalf("expected pairing URL with #pair=, got %q", issued.PairingURL)
	}

	jar, _ := cookiejar.New(nil)
	mobileClient := &http.Client{Jar: jar, Timeout: 3 * time.Second}

	// Wrong token rejected with 401.
	badPairResp, err := mobileClient.Post(st1.AccessURL+"/api/v1/remote/pair", "application/json", bytes.NewBufferString(`{"token":"invalid"}`))
	if err != nil {
		t.Fatalf("bad pair POST: %v", err)
	}
	badPairResp.Body.Close()
	if badPairResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token pair status = %d, want 401", badPairResp.StatusCode)
	}

	// Valid token pairs and sets HttpOnly cookie.
	pairBody, _ := json.Marshal(map[string]string{"token": issued.Token})
	pairResp, err := mobileClient.Post(st1.AccessURL+"/api/v1/remote/pair", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatalf("valid pair POST: %v", err)
	}
	pairResp.Body.Close()
	if pairResp.StatusCode != http.StatusOK {
		t.Fatalf("valid token pair status = %d, want 200", pairResp.StatusCode)
	}

	// Authenticated mobile client now reaches daemon API seamlessly!
	authedResp, err := mobileClient.Get(st1.AccessURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("authenticated GET health: %v", err)
	}
	authedResp.Body.Close()
	if authedResp.StatusCode != http.StatusOK {
		t.Fatalf("authenticated /api/v1/health status = %d, want 200", authedResp.StatusCode)
	}

	// 5. Revoke session -> mobile client immediately gets 401.
	if err := svc.RevokeSession(ctx, issued.Session.ID); err != nil {
		t.Fatalf("revoke session: %v", err)
	}
	revokedResp, err := mobileClient.Get(st1.AccessURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("post-revoke GET health: %v", err)
	}
	revokedResp.Body.Close()
	if revokedResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked session status = %d, want 401", revokedResp.StatusCode)
	}

	// 6. Disable remote access -> listener shuts down immediately.
	disabled := false
	st2, err := svc.UpdateConfig(ctx, appremote.UpdateConfigRequest{Enabled: &disabled})
	if err != nil {
		t.Fatalf("disable remote listener: %v", err)
	}
	if st2.Running || st2.Config.Enabled {
		t.Fatalf("expected stopped remote listener after disable, got %+v", st2)
	}
	if _, err := mobileClient.Get(st1.AccessURL + "/api/v1/health"); err == nil {
		t.Fatal("expected connection error after disabling remote listener")
	}
}
