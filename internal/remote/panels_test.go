package remote

import (
	"strings"
	"testing"
)

func TestRemoteAccessToPluginPanels(t *testing.T) {
	ticket := strings.Repeat("a", 43)
	for request, want := range map[string]bool{
		"POST /api/v1/plugins/acme.db/panel-sessions":                      true,
		"DELETE /api/v1/plugins/acme.db/panel-sessions/" + ticket:          true,
		"POST /api/v1/plugins/acme.db/panel-sessions/" + ticket + "/call":  true,
		"POST /api/v1/plugins/acme.db/panel-sessions/" + ticket + "/check": true,
		"GET /api/v1/plugins":                                                      false,
		"GET /api/v1/plugins/acme.db":                                              false,
		"GET /api/v1/plugins/acme.db/panel-sessions":                               false,
		"GET /api/v1/plugins/acme.db/panel-sessions/" + ticket:                     false,
		"POST /api/v1/plugins/acme.db/trust":                                       false,
		"POST /api/v1/plugins/acme.db/enable":                                      false,
		"POST /api/v1/plugins/panel-sessions/trust":                                false,
		"POST /api/v1/plugins/acme.db/panel-sessions/../trust":                     false,
		"POST /api/v1/plugins/acme.db/panel-sessions/" + ticket + "/call/../trust": false,
		"POST /api/v1/plugins/acme.db/panel-sessions/" + ticket + "/other":         false,
	} {
		method, path, _ := strings.Cut(request, " ")
		if got, reason := DecideRemoteEndpoint(method, path); got != want {
			t.Errorf("%q: %v (%s)", request, got, reason)
		}
	}

	page := "/api/v1/plugin-panels/" + ticket + "/"
	for request, want := range map[string]PanelPageKind{
		"GET " + page + "ui/index.html":                PanelPageAllowed,
		"HEAD " + page + "a.js":                        PanelPageAllowed,
		"POST " + page + "a.js":                        PanelPageRejected,
		"OPTIONS " + page + "a.js":                     PanelPageRejected,
		"GET " + page:                                  PanelPageRejected,
		"GET " + page + "../../bootstrap":              PanelPageRejected,
		"GET " + page + "a//b":                         PanelPageRejected,
		"GET /api/v1/plugin-panels/short/a.js":         PanelPageRejected,
		"GET /api/v1/plugin-panels/../bootstrap":       PanelPageRejected,
		"GET /api/v1/plugin-panels":                    PanelPageNo,
		"GET /api/v1/plugins":                          PanelPageNo,
		"GET /api/v1/bootstrap":                        PanelPageNo,
		"GET /x/api/v1/plugin-panels/" + ticket + "/a": PanelPageNo,
	} {
		method, path, _ := strings.Cut(request, " ")
		if got := DecideRemotePanelPage(method, path); got.Kind != want {
			t.Errorf("%q: %+v, want %s", request, got, want)
		}
	}
}
