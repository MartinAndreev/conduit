package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/remote"
)

func findTailscaleBinary() string {
	if bin, err := exec.LookPath("tailscale"); err == nil && bin != "" {
		return bin
	}
	if runtime.GOOS == "darwin" {
		const macAppCLI = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
		if st, err := os.Stat(macAppCLI); err == nil && !st.IsDir() {
			return macAppCLI
		}
	}
	return ""
}

// TailscaleProbe inspects the host for a live Tailscale interface and tailnet
// identity (MagicDNS name, CGNAT IP, login user).
type TailscaleProbe interface {
	Probe(ctx context.Context) domain.TailscaleInfo
}

// OSTailscaleProbe detects Tailscale using `tailscale status --json` (when
// installed) and falls back to scanning local network interfaces for Tailscale's
// 100.64.0.0/10 CGNAT or fd7a:115c:a1e0::/48 IPv6 addresses.
type OSTailscaleProbe struct{}

func (OSTailscaleProbe) Probe(ctx context.Context) domain.TailscaleInfo {
	var info domain.TailscaleInfo

	// 1. Try `tailscale status --json` for rich MagicDNS + user identity.
	if bin := findTailscaleBinary(); bin != "" {
		pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		out, runErr := exec.CommandContext(pCtx, bin, "status", "--json").Output()
		cancel()
		if runErr == nil && len(out) > 0 {
			var parsed struct {
				BackendState string `json:"BackendState"`
				Self         struct {
					DNSName      string   `json:"DNSName"`
					TailscaleIPs []string `json:"TailscaleIPs"`
					UserID       int64    `json:"UserID"`
				} `json:"Self"`
				User map[string]struct {
					LoginName string `json:"LoginName"`
				} `json:"User"`
			}
			if json.Unmarshal(out, &parsed) == nil {
				info.Backend = parsed.BackendState
				info.DNSName = strings.TrimSuffix(strings.TrimSpace(parsed.Self.DNSName), ".")
				for _, ip := range parsed.Self.TailscaleIPs {
					if domain.IsTailscaleIP(ip) {
						if strings.Contains(ip, ":") && info.IPv6 == "" {
							info.IPv6 = ip
						} else if !strings.Contains(ip, ":") && info.IPv4 == "" {
							info.IPv4 = ip
						}
					}
				}
				for _, u := range parsed.User {
					if strings.TrimSpace(u.LoginName) != "" {
						info.LoginName = strings.TrimSpace(u.LoginName)
						break
					}
				}
				if (info.IPv4 != "" || info.IPv6 != "") && (parsed.BackendState == "" || strings.EqualFold(parsed.BackendState, "Running")) {
					info.Available = true
					return info
				}
			}
		}
	}

	// 2. Fallback: scan OS network interfaces for Tailscale CGNAT / ULA IPs.
	ifaces, err := net.Interfaces()
	if err != nil {
		return info
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, aerr := iface.Addrs()
		if aerr != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			ipStr := ip.String()
			if !domain.IsTailscaleIP(ipStr) {
				continue
			}
			if ip.To4() != nil && info.IPv4 == "" {
				info.IPv4 = ipStr
			} else if ip.To4() == nil && info.IPv6 == "" {
				info.IPv6 = ipStr
			}
		}
	}
	if info.IPv4 != "" || info.IPv6 != "" {
		info.Available = true
		if info.Backend == "" {
			info.Backend = "Running"
		}
	}
	return info
}

// TailscaleServeController manages tailnet-only HTTPS termination via
// `tailscale serve` so Android Chrome / iOS Safari can install Conduit as a
// standalone full-screen PWA ("Install app") with a valid Tailscale TLS cert.
type TailscaleServeController interface {
	EnableHTTPS(ctx context.Context, upstreamURL string) error
	DisableHTTPS(ctx context.Context) error
}

// OSTailscaleServeController invokes the local Tailscale CLI (`tailscale serve`).
type OSTailscaleServeController struct{}

func (OSTailscaleServeController) EnableHTTPS(ctx context.Context, upstreamURL string) error {
	bin := findTailscaleBinary()
	if bin == "" {
		return fmt.Errorf("tailscale CLI not found; install Tailscale to enable HTTPS serve")
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, bin, "serve", "--bg", "--yes", "--https=443", upstreamURL)
	cmd.WaitDelay = 1 * time.Second

	var (
		bufMu sync.Mutex
		buf   bytes.Buffer
	)
	pw := &servePromptWatcher{
		onChunk: func(p []byte) {
			var text string
			_ = lockscope.WithMutexLock(&bufMu, func() error {
				_, _ = buf.Write(p)
				text = buf.String()
				return nil
			})
			// `tailscale serve` blocks indefinitely when Serve/HTTPS is not yet
			// enabled on the tailnet; cancel immediately once the enablement URL
			// has been printed so the UI can show it to the user right away.
			if strings.Contains(text, "https://login.tailscale.com/") &&
				(strings.Contains(text, "\n\n") || strings.Contains(text, "node=")) {
				cancel()
			}
		},
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	err := cmd.Run()
	var msg string
	_ = lockscope.WithMutexLock(&bufMu, func() error {
		msg = strings.TrimSpace(buf.String())
		return nil
	})
	if err != nil {
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("tailscale serve HTTPS failed: %s", msg)
	}
	return nil
}

type servePromptWatcher struct {
	onChunk func([]byte)
}

func (w *servePromptWatcher) Write(p []byte) (int, error) {
	if w.onChunk != nil {
		w.onChunk(p)
	}
	return len(p), nil
}

func (OSTailscaleServeController) DisableHTTPS(ctx context.Context) error {
	bin := findTailscaleBinary()
	if bin == "" {
		return nil
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(cmdCtx, bin, "serve", "--yes", "--https=443", "off").Run()
	return nil
}
