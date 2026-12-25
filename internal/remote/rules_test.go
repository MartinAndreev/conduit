package remote

import "testing"

func TestIsTailscaleIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"100.64.0.1", true},
		{"100.101.202.45", true},
		{"100.127.255.254", true},
		{"fd7a:115c:a1e0::42", true},
		{"0.0.0.0", false},
		{"127.0.0.1", false},
		{"192.168.1.50", false},
		{"10.0.0.5", false},
		{"8.8.8.8", false},
		{"not-an-ip", false},
	}
	for _, tc := range cases {
		if got := IsTailscaleIP(tc.ip); got != tc.want {
			t.Errorf("IsTailscaleIP(%q) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestDecideRemoteBind(t *testing.T) {
	// Default disabled -> BindDisabled.
	dec := DecideRemoteBind(BindFacts{Config: DefaultConfig()})
	if dec.Kind != BindDisabled {
		t.Fatalf("default bind = %+v, want disabled", dec)
	}

	// Enabled without Tailscale IP -> rejected (never binds 0.0.0.0).
	cfg := DefaultConfig()
	cfg.Enabled = true
	dec = DecideRemoteBind(BindFacts{Config: cfg, Tailscale: TailscaleInfo{Available: false, IPv4: "192.168.1.10"}})
	if dec.Kind != BindRejected {
		t.Fatalf("non-tailscale IP bind = %+v, want rejected", dec)
	}

	// Enabled with valid Tailscale CGNAT IP + MagicDNS -> allowed.
	dec = DecideRemoteBind(BindFacts{
		Config:    cfg,
		Tailscale: TailscaleInfo{Available: true, IPv4: "100.88.12.5", DNSName: "macbook.tailnet.ts.net."},
	})
	if dec.Kind != BindAllowed || dec.BindHost != "100.88.12.5" || dec.AccessHost != "macbook.tailnet.ts.net" {
		t.Fatalf("valid tailscale bind = %+v", dec)
	}

	// Invalid port -> rejected.
	badPort := cfg
	badPort.Port = 80
	dec = DecideRemoteBind(BindFacts{Config: badPort, Tailscale: TailscaleInfo{Available: true, IPv4: "100.88.12.5"}})
	if dec.Kind != BindRejected {
		t.Fatalf("privileged port bind = %+v, want rejected", dec)
	}
}

func TestDecideRemoteAuth(t *testing.T) {
	tokHash := HashToken("conduit-device-secret-123")

	// Disabled always denies even with valid token.
	if dec := DecideRemoteAuth(AuthFacts{
		Enabled:            false,
		RequireDeviceToken: true,
		ProvidedTokenHash:  tokHash,
		ActiveTokenHashes:  []string{tokHash},
	}); dec.Kind != AuthDenied {
		t.Fatalf("disabled remote must deny, got %+v", dec)
	}

	// Missing token -> denied.
	if dec := DecideRemoteAuth(AuthFacts{
		Enabled:            true,
		RequireDeviceToken: true,
		ActiveTokenHashes:  []string{tokHash},
	}); dec.Kind != AuthDenied {
		t.Fatalf("missing token must deny, got %+v", dec)
	}

	// Wrong token -> denied.
	if dec := DecideRemoteAuth(AuthFacts{
		Enabled:            true,
		RequireDeviceToken: true,
		ProvidedTokenHash:  HashToken("wrong"),
		ActiveTokenHashes:  []string{tokHash},
	}); dec.Kind != AuthDenied {
		t.Fatalf("wrong token must deny, got %+v", dec)
	}

	// Valid token -> allowed.
	dec := DecideRemoteAuth(AuthFacts{
		Enabled:            true,
		RequireDeviceToken: true,
		ProvidedTokenHash:  tokHash,
		ActiveTokenHashes:  []string{tokHash},
	})
	if dec.Kind != AuthAllowed || dec.MatchedIndex != 0 {
		t.Fatalf("valid token decision = %+v, want allowed index 0", dec)
	}

	// Fail-closed: RequireDeviceToken=false with empty allowlist must STILL deny.
	if dec := DecideRemoteAuth(AuthFacts{
		Enabled:            true,
		RequireDeviceToken: false,
	}); dec.Kind != AuthDenied {
		t.Fatalf("fail-closed auth must deny empty allowlist, got %+v", dec)
	}

	// Tailscale origin validation rejects public websites and accepts tailnet hosts.
	if DecideRemoteOrigin("https://evil.example.com", "macbook.tailnet.ts.net") {
		t.Fatal("must reject public origin")
	}
	if !DecideRemoteOrigin("https://macbook.tailnet.ts.net:47821", "macbook.tailnet.ts.net") {
		t.Fatal("must accept matching tailnet origin")
	}
	if !DecideRemoteOrigin("http://100.88.12.5:47821", "100.88.12.5") {
		t.Fatal("must accept tailscale CGNAT IP origin")
	}
}
