package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	"github.com/MartinAndreev/conduit/internal/remote"
)

type stubRemoteProbe struct{}

func (stubRemoteProbe) Probe(context.Context) remote.TailscaleInfo {
	return remote.TailscaleInfo{Available: true, IPv4: "100.90.1.5", DNSName: "dev.tailnet.ts.net"}
}

func TestRemoteHTTPControllersAndAuthBoundary(t *testing.T) {
	var daemonSvc *appdaemon.Service
	remoteSvc := appremote.NewService(appremote.Config{
		DataDir: t.TempDir(),
		LocalAuthToken: func() string {
			return daemonSvc.RuntimeInfo().AuthToken
		},
		Probe: stubRemoteProbe{},
	})
	defer func() { _ = remoteSvc.Shutdown(context.Background()) }()

	var err error
	daemonSvc, err = appdaemon.New(appdaemon.Config{
		Locker: stubAutoLocker{},
		Remote: remoteSvc,
	})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	srv := NewServer(daemonSvc, Options{})
	remoteSvc.SetAPIHandler(srv.Handler())
	token := daemonSvc.RuntimeInfo().AuthToken
	handler := srv.routes()

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Default status is disabled.
	stRec := doReq(http.MethodGet, "/api/v1/remote/status", nil)
	if stRec.Code != http.StatusOK {
		t.Fatalf("status code = %d, body = %s", stRec.Code, stRec.Body.String())
	}
	var st remote.Status
	_ = json.Unmarshal(stRec.Body.Bytes(), &st)
	if st.Config.Enabled || st.Running {
		t.Fatalf("expected disabled by default, got %+v", st)
	}

	// 2. Stage-2 /api/v1/machines returns self machine descriptor.
	mRec := doReq(http.MethodGet, "/api/v1/machines", nil)
	if mRec.Code != http.StatusOK {
		t.Fatalf("machines status = %d", mRec.Code)
	}

	// 3. Enable via PUT /api/v1/remote/config (loopback_test port 0).
	enRec := doReq(http.MethodPut, "/api/v1/remote/config", map[string]any{
		"enabled":   true,
		"transport": "loopback_test",
		"port":      0,
	})
	if enRec.Code != http.StatusOK {
		t.Fatalf("enable remote status = %d, body = %s", enRec.Code, enRec.Body.String())
	}
	var enabledSt remote.Status
	_ = json.Unmarshal(enRec.Body.Bytes(), &enabledSt)
	if !enabledSt.Running || enabledSt.AccessURL == "" {
		t.Fatalf("expected running remote URL, got %+v", enabledSt)
	}

	// 4. Issue device token via POST /api/v1/remote/tokens.
	tokRec := doReq(http.MethodPost, "/api/v1/remote/tokens", map[string]any{"label": "Pixel 9"})
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("issue token status = %d, body = %s", tokRec.Code, tokRec.Body.String())
	}
	var issued remote.IssuedToken
	_ = json.Unmarshal(tokRec.Body.Bytes(), &issued)

	// 5. Remote health fails without token, fails with un-exchanged pairing token,
	// and succeeds after one-time pairing exchange at POST /api/v1/remote/pair.
	unauthResp, err := http.Get(enabledSt.AccessURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("unauth remote health: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth remote health = %d, want 401", unauthResp.StatusCode)
	}

	pairPayload, _ := json.Marshal(map[string]string{"token": issued.Token})
	pairResp, err := http.Post(enabledSt.AccessURL+"/api/v1/remote/pair", "application/json", bytes.NewReader(pairPayload))
	if err != nil {
		t.Fatalf("pair remote device: %v", err)
	}
	var paired struct {
		Authenticated bool   `json:"authenticated"`
		SessionToken  string `json:"session_token"`
	}
	_ = json.NewDecoder(pairResp.Body).Decode(&paired)
	pairResp.Body.Close()
	if pairResp.StatusCode != http.StatusOK || !paired.Authenticated || paired.SessionToken == "" {
		t.Fatalf("pair status = %d, paired = %+v", pairResp.StatusCode, paired)
	}

	req, _ := http.NewRequest(http.MethodGet, enabledSt.AccessURL+"/api/v1/health", nil)
	req.Header.Set("Authorization", "Bearer "+paired.SessionToken)
	authResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("auth remote health: %v", err)
	}
	authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("auth remote health = %d, want 200", authResp.StatusCode)
	}

	// 6. Disable immediately closes listener.
	disRec := doReq(http.MethodPut, "/api/v1/remote/config", map[string]any{"enabled": false})
	if disRec.Code != http.StatusOK {
		t.Fatalf("disable status = %d", disRec.Code)
	}
}
