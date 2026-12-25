package remote

import (
	"context"
	"net"
	"net/http"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/remote"
)

// BoundEndpoint describes a running transport started by a RemoteTransportProvider.
type BoundEndpoint struct {
	Provider     domain.ProviderID
	ListenAddr   string
	AccessHost   string
	AccessURL    string
	HTTPSURL     string
	HTTPSWarning string
	Warning      string
	IsHTTPS      bool
	Stop         func(ctx context.Context) error
}

// RemoteTransportProvider is the Strategy port implemented by each pluggable
// remote transport (Tailscale, Local Wi-Fi LAN, Cloudflare Tunnel, LoopbackTest).
// All auth, pairing, rate limiting, WS/HTTP proxying, and PWA serving live once
// in remote.Service so providers own ONLY transport availability and binding.
type RemoteTransportProvider interface {
	ID() domain.ProviderID
	MatchesTransport(mode domain.TransportMode) bool
	Probe(ctx context.Context) domain.ProviderAvailability
	Start(ctx context.Context, cfg domain.Config, dec domain.BindDecision, handler http.Handler, baseCtx context.Context) (BoundEndpoint, error)
}

// LANProbe inspects local private Wi-Fi / Ethernet network interfaces.
type LANProbe interface {
	ProbeLAN(ctx context.Context) domain.LANInfo
}

// CloudflareProbe inspects local `cloudflared` availability.
type CloudflareProbe interface {
	ProbeCloudflare(ctx context.Context) domain.CloudflareInfo
}

// CloudflaredProcess represents one running `cloudflared` child tunnel process.
type CloudflaredProcess interface {
	PublicURL() string
	Stop(ctx context.Context) error
}

// CloudflaredRunner starts either a Quick Tunnel or Named Tunnel pointing at a
// loopback-only upstream URL (http://127.0.0.1:<port>).
type CloudflaredRunner interface {
	StartQuickTunnel(ctx context.Context, binaryPath, upstreamURL string) (CloudflaredProcess, error)
	StartNamedTunnel(ctx context.Context, binaryPath, tunnelToken, hostname string) (CloudflaredProcess, error)
}

// TunnelSecretStore abstracts OS Keychain storage for optional Cloudflare Named
// Tunnel tokens (never persisted in JSON or Turso).
type TunnelSecretStore interface {
	GetTunnelToken(ctx context.Context) (string, error)
	SetTunnelToken(ctx context.Context, token string) error
	DeleteTunnelToken(ctx context.Context) error
}

func startHTTPServer(ln net.Listener, handler http.Handler, baseCtx context.Context) *http.Server {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return baseCtx
		},
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return srv
}

func stopHTTPServer(ctx context.Context, srv *http.Server, ln net.Listener) {
	shCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if srv != nil {
		_ = srv.Shutdown(shCtx)
		_ = srv.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
}
