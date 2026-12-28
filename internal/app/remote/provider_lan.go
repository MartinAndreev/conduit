package remote

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/remote"
)

// OSLANProbe discovers active private Wi-Fi / Ethernet LAN interfaces via net.Interfaces.
type OSLANProbe struct{}

func (OSLANProbe) ProbeLAN(_ context.Context) domain.LANInfo {
	ifaces, err := net.Interfaces()
	if err != nil {
		return domain.LANInfo{}
	}
	var (
		bestV4      string
		bestV6      string
		bestIface   string
		bestScore   = -1
		allAddrs    []string
	)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualOrTunnelIface(iface.Name) {
			continue
		}
		addrs, aerr := iface.Addrs()
		if aerr != nil {
			continue
		}
		score := interfacePreferenceScore(iface.Name)
		for _, raw := range addrs {
			ipNet, ok := raw.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ipStr := ipNet.IP.String()
			if !domain.IsPrivateLANIP(ipStr) {
				continue
			}
			if !slices.Contains(allAddrs, ipStr) {
				allAddrs = append(allAddrs, ipStr)
			}
			if ipNet.IP.To4() != nil {
				if bestV4 == "" || score > bestScore {
					bestV4 = ipStr
					bestIface = iface.Name
					bestScore = score
				}
			} else if bestV6 == "" {
				bestV6 = ipStr
				if bestIface == "" {
					bestIface = iface.Name
				}
			}
		}
	}
	return domain.LANInfo{
		Available:     bestV4 != "" || bestV6 != "",
		IPv4:          bestV4,
		IPv6:          bestV6,
		InterfaceName: bestIface,
		Addresses:     allAddrs,
	}
}

func isVirtualOrTunnelIface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"utun", "tailscale", "wg", "tun", "tap", "docker", "br-", "veth", "virbr", "vmnet", "awdl", "llw", "bridge"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func interfacePreferenceScore(name string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case lower == "en0" || strings.HasPrefix(lower, "wlan") || strings.HasPrefix(lower, "wi-fi"):
		return 100
	case strings.HasPrefix(lower, "en") || strings.HasPrefix(lower, "eth"):
		return 80
	default:
		return 10
	}
}

// lanProvider implements RemoteTransportProvider for Local Wi-Fi / LAN access
// bound strictly to a verified private interface IP (never 0.0.0.0 or public IP).
type lanProvider struct {
	probe LANProbe
}

var _ RemoteTransportProvider = (*lanProvider)(nil)

func (p *lanProvider) ID() domain.ProviderID {
	return domain.ProviderLAN
}

func (p *lanProvider) MatchesTransport(mode domain.TransportMode) bool {
	return mode == domain.TransportLAN
}

func (p *lanProvider) Probe(ctx context.Context) domain.ProviderAvailability {
	info := p.probe.ProbeLAN(ctx)
	summary := "No private Wi-Fi / LAN interface detected"
	detail := ""
	if info.Available {
		summary = "Same Wi-Fi / office network (zero dependencies)"
		if info.IPv4 != "" {
			detail = info.IPv4
			if info.InterfaceName != "" {
				detail += " (" + info.InterfaceName + ")"
			}
		} else {
			detail = info.IPv6
		}
	}
	return domain.ProviderAvailability{
		ID:               domain.ProviderLAN,
		Label:            "Local Wi-Fi (LAN)",
		Available:        info.Available,
		Summary:          summary,
		Detail:           detail,
		SupportsHTTPS:    false,
		RequiresInternet: false,
		Addresses:        info.Addresses,
	}
}

func (p *lanProvider) Start(
	_ context.Context,
	_ domain.Config,
	dec domain.BindDecision,
	handler http.Handler,
	baseCtx context.Context,
) (BoundEndpoint, error) {
	if !domain.IsPrivateLANIP(dec.BindHost) {
		return BoundEndpoint{}, fmt.Errorf("%w: refusing to bind non-private LAN host %q", domain.ErrInvalidConfig, dec.BindHost)
	}
	bindAddr := net.JoinHostPort(dec.BindHost, strconv.Itoa(dec.Port))
	ln, err := net.Listen("tcp", bindAddr)
	if err != nil {
		return BoundEndpoint{}, fmt.Errorf("bind LAN listener %s: %w", bindAddr, err)
	}
	actualAddr := ln.Addr().String()
	_, actualPort, _ := net.SplitHostPort(actualAddr)
	srv := startHTTPServer(ln, handler, baseCtx)

	return BoundEndpoint{
		Provider:   domain.ProviderLAN,
		ListenAddr: actualAddr,
		AccessHost: dec.AccessHost,
		AccessURL:  fmt.Sprintf("http://%s", net.JoinHostPort(dec.AccessHost, actualPort)),
		IsHTTPS:    false,
		Stop: func(stopCtx context.Context) error {
			stopHTTPServer(stopCtx, srv, ln)
			return nil
		},
	}, nil
}
