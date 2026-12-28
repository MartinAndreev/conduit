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

func TestRemoteSecurityHardeningWave1(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	localSecret := "local-daemon-master-token-secret"

	var sawAuthOnEvents string
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		sawAuthOnEvents = r.Header.Get("Authorization")
		// Mirror authenticateWS: reject invalid tickets when no Authorization header is injected.
		if sawAuthOnEvents != "" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Query().Get("ticket") != "valid-ticket" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	apiMux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+localSecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"state":"running"}`))
	})
	apiMux.HandleFunc("POST /api/v1/shutdown", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("remote client must NEVER reach /api/v1/shutdown")
		w.WriteHeader(http.StatusOK)
	})

	newSvc := func() *appremote.Service {
		return appremote.NewService(appremote.Config{
			DataDir:        dataDir,
			InstanceID:     "daemon-sec-test",
			MachineName:    "sec-mac",
			LocalAuthToken: func() string { return localSecret },
			APIHandler:     apiMux,
			Probe:          stubProbe{info: domain.TailscaleInfo{Available: true, IPv4: "100.88.1.2", DNSName: "mac.tailnet.ts.net"}},
		})
	}

	svc := newSvc()
	defer func() { _ = svc.Shutdown(context.Background()) }()

	enabled := true
	mode := domain.TransportLoopbackTest
	port := 0
	st, err := svc.UpdateConfig(ctx, appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
		Port:      &port,
	})
	if err != nil {
		t.Fatalf("enable remote: %v", err)
	}

	// S1 (CRITICAL): /api/v1/events?ticket=fake MUST NOT get Authorization injected by proxy!
	req, _ := http.NewRequest(http.MethodGet, st.AccessURL+"/api/v1/events?ticket=fake", nil)
	req.Header.Set("Authorization", "Bearer spoofed")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET events fake ticket: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("S1 regression: forged ticket returned HTTP %d (sawAuth=%q), want 401", resp.StatusCode, sawAuthOnEvents)
	}
	if sawAuthOnEvents != "" {
		t.Fatalf("S1 regression: proxy leaked Authorization header %q on ticket WS request", sawAuthOnEvents)
	}

	// T2 (CORS): foreign *.ts.net origin must be rejected!
	corsReq, _ := http.NewRequest(http.MethodGet, st.AccessURL+"/api/v1/bootstrap", nil)
	corsReq.Header.Set("Origin", "https://evil-peer.tailnet.ts.net")
	corsResp, err := http.DefaultClient.Do(corsReq)
	if err != nil {
		t.Fatalf("CORS test: %v", err)
	}
	corsResp.Body.Close()
	if corsResp.StatusCode != http.StatusForbidden {
		t.Fatalf("T2 regression: foreign *.ts.net origin got %d, want 403", corsResp.StatusCode)
	}

	// S7: issue one-time pairing token, pair once -> succeeds; replay same pairing token -> 401!
	issued, err := svc.IssueDeviceToken(ctx, "iPhone 16")
	if err != nil {
		t.Fatalf("IssueDeviceToken: %v", err)
	}

	// Un-exchanged pairing token must NOT work as a Bearer token or ?token= query param!
	qResp, err := http.Get(st.AccessURL + "/api/v1/health?token=" + issued.Token)
	if err != nil {
		t.Fatalf("query token check: %v", err)
	}
	qResp.Body.Close()
	if qResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("query token should be rejected with 401, got %d", qResp.StatusCode)
	}

	jar, _ := cookiejar.New(nil)
	mobile := &http.Client{Jar: jar, Timeout: 3 * time.Second}
	pairBody, _ := json.Marshal(map[string]string{"token": issued.Token})
	pairResp, err := mobile.Post(st.AccessURL+"/api/v1/remote/pair", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatalf("first pair: %v", err)
	}
	var pairPayload struct {
		Authenticated bool   `json:"authenticated"`
		SessionToken  string `json:"session_token"`
	}
	_ = json.NewDecoder(pairResp.Body).Decode(&pairPayload)
	pairResp.Body.Close()
	if pairResp.StatusCode != http.StatusOK || !pairPayload.Authenticated || pairPayload.SessionToken == "" || pairPayload.SessionToken == issued.Token {
		t.Fatalf("expected fresh session_token minted on pair, got status=%d payload=%+v", pairResp.StatusCode, pairPayload)
	}

	// Replaying the same one-time pairing token MUST fail with 401!
	replayResp, err := http.Post(st.AccessURL+"/api/v1/remote/pair", "application/json", bytes.NewReader(pairBody))
	if err != nil {
		t.Fatalf("replay pair: %v", err)
	}
	replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("S7 regression: replayed pairing token got %d, want 401", replayResp.StatusCode)
	}

	// T1: paired device can hit allowed endpoints (/health) but MUST get 403 on admin endpoints!
	okHealth, err := mobile.Get(st.AccessURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("paired health: %v", err)
	}
	okHealth.Body.Close()
	if okHealth.StatusCode != http.StatusOK {
		t.Fatalf("paired GET /health = %d, want 200", okHealth.StatusCode)
	}

	forbiddenRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/shutdown"},
		{http.MethodPut, "/api/v1/remote/config"},
		{http.MethodPost, "/api/v1/remote/tokens"},
		{http.MethodPost, "/api/v1/projects/p1/terminals"},
		{http.MethodGet, "/api/v1/browser/tabs"},
		{http.MethodGet, "/api/v1/plugins"},
		{http.MethodGet, "/api/v1/credentials"},
		{http.MethodPut, "/api/v1/projects/p1/file"},
		{http.MethodPost, "/api/v1/projects"},
	}
	for _, fr := range forbiddenRoutes {
		fReq, _ := http.NewRequest(fr.method, st.AccessURL+fr.path, strings.NewReader(`{}`))
		fResp, err := mobile.Do(fReq)
		if err != nil {
			t.Fatalf("%s %s: %v", fr.method, fr.path, err)
		}
		fResp.Body.Close()
		if fResp.StatusCode != http.StatusForbidden {
			t.Fatalf("T1 regression: %s %s returned %d, want 403", fr.method, fr.path, fResp.StatusCode)
		}
	}

	// T9: Paired device session MUST survive daemon Shutdown + restart!
	if err := svc.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	svc2 := newSvc()
	defer func() { _ = svc2.Shutdown(context.Background()) }()
	st2, err := svc2.UpdateConfig(ctx, appremote.UpdateConfigRequest{
		Enabled:   &enabled,
		Transport: &mode,
		Port:      &port,
	})
	if err != nil {
		t.Fatalf("re-enable after restart: %v", err)
	}
	// Present the persisted session token as Bearer to the restarted daemon.
	afterReq, _ := http.NewRequest(http.MethodGet, st2.AccessURL+"/api/v1/health", nil)
	afterReq.Header.Set("Authorization", "Bearer "+pairPayload.SessionToken)
	afterResp, err := http.DefaultClient.Do(afterReq)
	if err != nil {
		t.Fatalf("post-restart health: %v", err)
	}
	afterResp.Body.Close()
	if afterResp.StatusCode != http.StatusOK {
		t.Fatalf("T9 regression: paired session lost after daemon restart (status %d)", afterResp.StatusCode)
	}
}
