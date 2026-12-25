package remote

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/remote"
)

// tailscaleProvider implements RemoteTransportProvider for Tailscale CGNAT/ULA
// interfaces plus optional `tailscale serve` HTTPS termination (preserving CON-22 1:1).
type tailscaleProvider struct {
	probe TailscaleProbe
	serve TailscaleServeController
}

var _ RemoteTransportProvider = (*tailscaleProvider)(nil)

func (p *tailscaleProvider) ID() domain.ProviderID {
	return domain.ProviderTailscale
}

func (p *tailscaleProvider) MatchesTransport(mode domain.TransportMode) bool {
	return mode == "" || mode == domain.TransportTailscaleInterface || mode == domain.TransportTSNet
}

func (p *tailscaleProvider) Probe(ctx context.Context) domain.ProviderAvailability {
	info := p.probe.Probe(ctx)
	var addrs []string
	if info.IPv4 != "" {
		addrs = append(addrs, info.IPv4)
	}
	if info.IPv6 != "" {
		addrs = append(addrs, info.IPv6)
	}
	summary := "Tailscale not detected on this host"
	detail := ""
	if info.Available {
		summary = "Private mesh VPN ready"
		if info.DNSName != "" {
			detail = info.DNSName
		} else if info.IPv4 != "" {
			detail = info.IPv4
		}
	}
	return domain.ProviderAvailability{
		ID:               domain.ProviderTailscale,
		Label:            "Tailscale",
		Available:        info.Available,
		Summary:          summary,
		Detail:           detail,
		InstallHint:      "brew install --cask tailscale",
		SupportsHTTPS:    true,
		RequiresInternet: false,
		Addresses:        addrs,
	}
}

func (p *tailscaleProvider) Start(
	ctx context.Context,
	cfg domain.Config,
	dec domain.BindDecision,
	handler http.Handler,
	baseCtx context.Context,
) (BoundEndpoint, error) {
	bindAddr := net.JoinHostPort(dec.BindHost, strconv.Itoa(dec.Port))
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return BoundEndpoint{}, fmt.Errorf("bind tailscale listener %s: %w", bindAddr, err)
	}
	actualAddr := ln.Addr().String()
	_, actualPort, _ := net.SplitHostPort(actualAddr)
	accessURL := fmt.Sprintf("http://%s", net.JoinHostPort(dec.AccessHost, actualPort))
	srv := startHTTPServer(ln, handler, baseCtx)

	tsInfo := p.probe.Probe(ctx)
	var (
		lbLn         net.Listener
		lbSrv        *http.Server
		httpsURL     string
		httpsWarning string
	)
	if cfg.EnableHTTPS {
		if tsInfo.DNSName == "" {
			httpsWarning = "Tailscale MagicDNS hostname is unavailable; enable MagicDNS & HTTPS Certificates in Tailscale Admin Console."
		} else {
			var lbErr error
			lbLn, lbErr = net.Listen("tcp", "127.0.0.1:0")
			if lbErr != nil {
				httpsWarning = fmt.Sprintf("failed to bind local Tailscale Serve upstream: %v", lbErr)
			} else {
				lbSrv = startHTTPServer(lbLn, handler, baseCtx)
				upstream := "http://" + lbLn.Addr().String()
				if serveErr := p.serve.EnableHTTPS(ctx, upstream); serveErr != nil {
					stopHTTPServer(ctx, lbSrv, lbLn)
					lbSrv = nil
					lbLn = nil
					httpsWarning = serveErr.Error()
				} else {
					httpsURL = "https://" + strings.TrimSuffix(tsInfo.DNSName, ".")
					accessURL = httpsURL
				}
			}
		}
	}

	return BoundEndpoint{
		Provider:     domain.ProviderTailscale,
		ListenAddr:   actualAddr,
		AccessHost:   dec.AccessHost,
		AccessURL:    accessURL,
		HTTPSURL:     httpsURL,
		HTTPSWarning: httpsWarning,
		IsHTTPS:      httpsURL != "",
		Stop: func(stopCtx context.Context) error {
			if httpsURL != "" && p.serve != nil {
				_ = p.serve.DisableHTTPS(stopCtx)
			}
			stopHTTPServer(stopCtx, lbSrv, lbLn)
			stopHTTPServer(stopCtx, srv, ln)
			return nil
		},
	}, nil
}

// loopbackTestProvider implements RemoteTransportProvider for deterministic
// automated integration tests on 127.0.0.1.
type loopbackTestProvider struct{}

var _ RemoteTransportProvider = (*loopbackTestProvider)(nil)

func (p *loopbackTestProvider) ID() domain.ProviderID { return domain.ProviderLoopback }
func (p *loopbackTestProvider) MatchesTransport(mode domain.TransportMode) bool {
	return mode == domain.TransportLoopbackTest
}
func (p *loopbackTestProvider) Probe(context.Context) domain.ProviderAvailability {
	return domain.ProviderAvailability{
		ID:        domain.ProviderLoopback,
		Label:     "Loopback Test",
		Available: true,
	}
}
func (p *loopbackTestProvider) Start(
	_ context.Context,
	_ domain.Config,
	dec domain.BindDecision,
	handler http.Handler,
	baseCtx context.Context,
) (BoundEndpoint, error) {
	bindAddr := net.JoinHostPort(dec.BindHost, strconv.Itoa(dec.Port))
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return BoundEndpoint{}, fmt.Errorf("bind loopback test listener %s: %w", bindAddr, err)
	}
	actualAddr := ln.Addr().String()
	_, actualPort, _ := net.SplitHostPort(actualAddr)
	srv := startHTTPServer(ln, handler, baseCtx)
	return BoundEndpoint{
		Provider:   domain.ProviderLoopback,
		ListenAddr: actualAddr,
		AccessHost: dec.AccessHost,
		AccessURL:  fmt.Sprintf("http://%s", net.JoinHostPort(dec.AccessHost, actualPort)),
		Stop: func(stopCtx context.Context) error {
			stopHTTPServer(stopCtx, srv, ln)
			return nil
		},
	}, nil
}
