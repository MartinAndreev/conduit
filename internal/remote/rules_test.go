package remote

import (
	"testing"
	"time"
)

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
	if !DecideRemoteOrigin("https://happy-cat.trycloudflare.com", "happy-cat.trycloudflare.com") {
		t.Fatal("must accept exact bound cloudflare tunnel origin")
	}
	if DecideRemoteOrigin("https://other-site.trycloudflare.com", "happy-cat.trycloudflare.com") {
		t.Fatal("must reject different trycloudflare origin")
	}
}

func TestIsPrivateLANIPAndDecideRemoteBindLANAndCloudflare(t *testing.T) {
	for _, valid := range []string{"192.168.1.42", "10.0.0.15", "172.16.5.9", "fd12:3456:789a::1"} {
		if !IsPrivateLANIP(valid) {
			t.Errorf("expected %q to be valid private LAN IP", valid)
		}
	}
	for _, invalid := range []string{"0.0.0.0", "::", "127.0.0.1", "8.8.8.8", "169.254.1.1", "100.64.1.10", "fd7a:115c:a1e0::1"} {
		if IsPrivateLANIP(invalid) {
			t.Errorf("expected %q to be REJECTED as private LAN IP", invalid)
		}
	}

	lanNoToken := DecideRemoteBind(BindFacts{
		Config: Config{Enabled: true, Transport: TransportLAN, Port: DefaultRemotePort, RequireDeviceToken: false},
		LAN:    LANInfo{Available: true, IPv4: "192.168.1.42", Addresses: []string{"192.168.1.42"}},
	})
	if lanNoToken.Kind != BindRejected {
		t.Fatalf("expected LAN without RequireDeviceToken rejected, got %+v", lanNoToken)
	}

	lanAllowed := DecideRemoteBind(BindFacts{
		Config: Config{Enabled: true, Transport: TransportLAN, Port: DefaultRemotePort, RequireDeviceToken: true},
		LAN:    LANInfo{Available: true, IPv4: "192.168.1.42", Addresses: []string{"192.168.1.42"}},
	})
	if lanAllowed.Kind != BindAllowed || lanAllowed.BindHost != "192.168.1.42" {
		t.Fatalf("expected LAN bind allowed, got %+v", lanAllowed)
	}

	lanWildcard := DecideRemoteBind(BindFacts{
		Config: Config{Enabled: true, Transport: TransportLAN, Port: DefaultRemotePort, LANBindIP: "0.0.0.0"},
		LAN:    LANInfo{Available: true, IPv4: "192.168.1.42", Addresses: []string{"192.168.1.42"}},
	})
	if lanWildcard.Kind != BindRejected {
		t.Fatalf("expected wildcard LAN bind rejected, got %+v", lanWildcard)
	}

	cfMissing := DecideRemoteBind(BindFacts{
		Config:     Config{Enabled: true, Transport: TransportCloudflare},
		Cloudflare: CloudflareInfo{Available: false},
	})
	if cfMissing.Kind != BindRejected {
		t.Fatalf("expected missing cloudflared rejected, got %+v", cfMissing)
	}

	cfQuick := DecideRemoteBind(BindFacts{
		Config:     Config{Enabled: true, Transport: TransportCloudflare, CloudflareMode: CloudflareModeQuick, RequireDeviceToken: true},
		Cloudflare: CloudflareInfo{Available: true, BinaryPath: "/opt/homebrew/bin/cloudflared"},
	})
	if cfQuick.Kind != BindAllowed || cfQuick.BindHost != "127.0.0.1" || cfQuick.Port != 0 {
		t.Fatalf("expected Cloudflare Quick Tunnel loopback bind, got %+v", cfQuick)
	}

	cfNamedNoToken := DecideRemoteBind(BindFacts{
		Config:     Config{Enabled: true, Transport: TransportCloudflare, CloudflareMode: CloudflareModeNamed, CloudflareHostname: "conduit.example.com"},
		Cloudflare: CloudflareInfo{Available: true},
	})
	if cfNamedNoToken.Kind != BindRejected {
		t.Fatalf("expected Named Tunnel without token rejected, got %+v", cfNamedNoToken)
	}
}

func TestPairRateLimiter(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	rl := NewPairRateLimiter(3, 5*time.Minute, func() time.Time { return now })

	for i := 0; i < 3; i++ {
		if ok, _ := rl.Check("203.0.113.10"); !ok {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
		rl.RecordFailure("203.0.113.10")
	}
	if ok, retry := rl.Check("203.0.113.10"); ok || retry <= 0 {
		t.Fatalf("4th attempt should be rate-limited, got ok=%v retry=%v", ok, retry)
	}
	if ok, _ := rl.Check("203.0.113.99"); !ok {
		t.Fatal("independent client IP should not be rate-limited")
	}
	now = now.Add(6 * time.Minute)
	if ok, _ := rl.Check("203.0.113.10"); !ok {
		t.Fatal("client should be allowed after rate-limit window expires")
	}
}

func TestPhonesCannotUpdateConduit(t *testing.T) {
	for _, path := range []string{"", "/check", "/settings", "/install", "?x=1"} {
		for _, method := range []string{"GET", "POST", "PUT"} {
			if allowed, reason := DecideRemoteEndpoint(method, "/api/v1/updates"+path); allowed || reason == "" {
				t.Errorf("%s %s is allowed", method, path)
			}
		}
	}
}
