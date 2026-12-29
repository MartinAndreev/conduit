package remote_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	domain "github.com/MartinAndreev/conduit/internal/remote"
)

func TestPanelFilesNeedOnlyTheirTicket(t *testing.T) {
	ctx := context.Background()
	const secret = "local-daemon-internal-token"
	var got *http.Request
	svc := appremote.NewService(appremote.Config{
		DataDir:        t.TempDir(),
		LocalAuthToken: func() string { return secret },
		APIHandler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r
			w.Header().Set("Content-Security-Policy", "default-src 'none'")
		}),
		SPAHandler: http.NotFoundHandler(),
		Probe:      stubProbe{info: domain.TailscaleInfo{Available: true, IPv4: "100.88.1.2"}},
	})
	defer func() { _ = svc.Shutdown(context.Background()) }()
	enabled, mode, port := true, domain.TransportLoopbackTest, 0
	status, err := svc.UpdateConfig(ctx, appremote.UpdateConfigRequest{Enabled: &enabled, Transport: &mode, Port: &port})
	if err != nil {
		t.Fatal(err)
	}
	device, err := svc.IssueDeviceToken(ctx, "phone")
	if err != nil {
		t.Fatal(err)
	}
	paired, err := http.Post(status.AccessURL+"/api/v1/remote/pair", "application/json", strings.NewReader(`{"token":"`+device.Token+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	paired.Body.Close()
	cookies := paired.Cookies()
	if len(cookies) == 0 {
		t.Fatalf("pairing: %d", paired.StatusCode)
	}

	ticket := strings.Repeat("A", 43)
	page := "/api/v1/plugin-panels/" + ticket + "/ui/_conduit.html"
	sessions := "/api/v1/plugins/acme.db/panel-sessions"
	for _, tt := range []struct {
		name, method, path, origin string
		paired                     bool
		status                     int
		forwarded                  string
	}{
		{name: "file without a device", method: "GET", path: page, origin: "null", status: 200},
		{name: "file with a device", method: "GET", path: page, paired: true, status: 200},
		{name: "write to a file", method: "POST", path: page, paired: true, status: 403},
		{name: "out of the folder", method: "GET", path: "/api/v1/plugin-panels/" + ticket + "/..%2f..%2fhealth", status: 403},
		{name: "short ticket", method: "GET", path: "/api/v1/plugin-panels/x/a.js", status: 403},
		{name: "session without a device", method: "POST", path: sessions, status: 401},
		{name: "session with a device", method: "POST", path: sessions, paired: true, status: 200, forwarded: "Bearer " + secret},
		{name: "session from a panel", method: "POST", path: sessions, paired: true, origin: "null", status: 403},
		{name: "plugins stay local", method: "GET", path: "/api/v1/plugins", paired: true, status: 403},
		{name: "approval stays local", method: "POST", path: "/api/v1/plugins/acme.db/approve", paired: true, status: 403},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got = nil
			req, err := http.NewRequest(tt.method, status.AccessURL+tt.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.paired {
				req.AddCookie(cookies[0])
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tt.status || (got != nil) != (tt.status == 200) {
				t.Fatalf("status = %d, want %d, reached the API: %v", resp.StatusCode, tt.status, got != nil)
			}
			if got != nil && (got.Header.Get("Authorization") != tt.forwarded || got.Header.Get("Cookie") != "" && tt.forwarded == "") {
				t.Fatalf("headers = %v, want Authorization %q", got.Header, tt.forwarded)
			}
		})
	}
}
