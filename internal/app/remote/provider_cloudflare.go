package remote

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/remote"
)

var (
	tryCloudflareURLRe = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)
	cloudflaredVerRe   = regexp.MustCompile(`version\s+([^\s]+)`)
)

// OSCloudflareProbe checks for `cloudflared` on PATH and reads its version.
type OSCloudflareProbe struct {
	Secrets TunnelSecretStore
}

func (p OSCloudflareProbe) ProbeCloudflare(ctx context.Context) domain.CloudflareInfo {
	info := domain.CloudflareInfo{
		TunnelMode: domain.CloudflareModeQuick,
	}
	if p.Secrets != nil {
		if tok, err := p.Secrets.GetTunnelToken(ctx); err == nil && strings.TrimSpace(tok) != "" {
			info.NamedConfigured = true
		}
	}
	bin, err := exec.LookPath("cloudflared")
	if err != nil {
		return info
	}
	info.Available = true
	info.BinaryPath = bin

	vctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(vctx, bin, "--version")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if cmd.Run() == nil {
		if m := cloudflaredVerRe.FindStringSubmatch(out.String()); len(m) == 2 {
			info.Version = strings.TrimSpace(m[1])
		}
	}
	return info
}

// OSCloudflaredRunner manages live `cloudflared` child processes and guarantees
// instant process termination on Stop.
type OSCloudflaredRunner struct {
	StartupTimeout time.Duration
}

type osCloudflaredProc struct {
	cmd       *exec.Cmd
	publicURL string
	doneCh    chan struct{}
	stopOnce  sync.Once
}

func (p *osCloudflaredProc) PublicURL() string { return p.publicURL }

func (p *osCloudflaredProc) Stop(ctx context.Context) error {
	p.stopOnce.Do(func() {
		if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		select {
		case <-p.doneCh:
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	})
	return nil
}

func (r OSCloudflaredRunner) startupTimeout() time.Duration {
	if r.StartupTimeout > 0 {
		return r.StartupTimeout
	}
	return 20 * time.Second
}

func (r OSCloudflaredRunner) StartQuickTunnel(ctx context.Context, binaryPath, upstreamURL string) (CloudflaredProcess, error) {
	cmd := exec.Command(binaryPath, "tunnel", "--no-autoupdate", "--url", upstreamURL)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("cloudflared stderr pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("cloudflared stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start cloudflared quick tunnel: %w", err)
	}

	urlCh := make(chan string, 1)
	doneCh := make(chan struct{})
	var tailMu sync.Mutex
	var lastErrLine string

	scanStream := func(rd io.Reader) {
		scanner := bufio.NewScanner(rd)
		for scanner.Scan() {
			line := scanner.Text()
			if m := tryCloudflareURLRe.FindString(line); m != "" {
				select {
				case urlCh <- m:
				default:
				}
			}
			if strings.Contains(strings.ToLower(line), "err") || strings.Contains(strings.ToLower(line), "failed") {
				_ = lockscope.WithMutexLock(&tailMu, func() error {
					lastErrLine = strings.TrimSpace(line)
					return nil
				})
			}
		}
	}

	go scanStream(stderr)
	go scanStream(stdout)
	go func() {
		_ = cmd.Wait()
		close(doneCh)
	}()

	timer := time.NewTimer(r.startupTimeout())
	defer timer.Stop()

	select {
	case pubURL := <-urlCh:
		return &osCloudflaredProc{
			cmd:       cmd,
			publicURL: pubURL,
			doneCh:    doneCh,
		}, nil
	case <-doneCh:
		var msg string
		_ = lockscope.WithMutexLock(&tailMu, func() error {
			msg = lastErrLine
			return nil
		})
		if msg == "" {
			msg = "cloudflared exited before publishing a trycloudflare.com URL"
		}
		return nil, errors.New(msg)
	case <-timer.C:
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return nil, errors.New("timed out waiting for cloudflared Quick Tunnel URL (check internet connectivity)")
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return nil, ctx.Err()
	}
}

func (r OSCloudflaredRunner) StartNamedTunnel(ctx context.Context, binaryPath, tunnelToken, hostname string) (CloudflaredProcess, error) {
	if strings.TrimSpace(tunnelToken) == "" {
		return nil, errors.New("cloudflare named tunnel token is required")
	}
	// Pass tunnel token exclusively via TUNNEL_TOKEN environment variable, never CLI argv.
	cmd := exec.Command(binaryPath, "tunnel", "--no-autoupdate", "run")
	cmd.Env = append(os.Environ(), "TUNNEL_TOKEN="+strings.TrimSpace(tunnelToken))
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start cloudflared named tunnel: %w", err)
	}
	doneCh := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(doneCh)
	}()

	// Brief readiness grace check to catch immediate invalid-token exits.
	select {
	case <-doneCh:
		return nil, errors.New("cloudflared named tunnel exited immediately (verify your tunnel token in OS Keychain)")
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return nil, ctx.Err()
	case <-time.After(600 * time.Millisecond):
	}

	return &osCloudflaredProc{
		cmd:       cmd,
		publicURL: "https://" + strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(hostname), "https://"), "http://"),
		doneCh:    doneCh,
	}, nil
}

// cloudflareProvider implements RemoteTransportProvider for Cloudflare Tunnel
// (Quick Tunnel & Named Tunnel) with a loopback-only upstream HTTP server.
type cloudflareProvider struct {
	probe   CloudflareProbe
	runner  CloudflaredRunner
	secrets TunnelSecretStore
}

var _ RemoteTransportProvider = (*cloudflareProvider)(nil)

func (p *cloudflareProvider) ID() domain.ProviderID {
	return domain.ProviderCloudflare
}

func (p *cloudflareProvider) MatchesTransport(mode domain.TransportMode) bool {
	return mode == domain.TransportCloudflare
}

func (p *cloudflareProvider) Probe(ctx context.Context) domain.ProviderAvailability {
	info := p.probe.ProbeCloudflare(ctx)
	summary := "Install cloudflared for instant HTTPS over 4G/5G ($0)"
	detail := ""
	if info.Available {
		summary = "Instant HTTPS tunnel for 4G/5G & Install App ($0 Quick Tunnel)"
		if info.Version != "" {
			detail = "cloudflared " + info.Version
		} else {
			detail = info.BinaryPath
		}
	}
	return domain.ProviderAvailability{
		ID:               domain.ProviderCloudflare,
		Label:            "Cloudflare Tunnel",
		Available:        info.Available,
		Summary:          summary,
		Detail:           detail,
		InstallHint:      "brew install cloudflared",
		SupportsHTTPS:    true,
		RequiresInternet: true,
	}
}

func (p *cloudflareProvider) Start(
	ctx context.Context,
	cfg domain.Config,
	dec domain.BindDecision,
	handler http.Handler,
	baseCtx context.Context,
) (BoundEndpoint, error) {
	info := p.probe.ProbeCloudflare(ctx)
	if !info.Available {
		return BoundEndpoint{}, fmt.Errorf("%w: cloudflared CLI not found on PATH", domain.ErrProviderUnavailable)
	}

	// Always bind upstream strictly to loopback (127.0.0.1:0) — never LAN or 0.0.0.0.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return BoundEndpoint{}, fmt.Errorf("bind loopback upstream for cloudflared: %w", err)
	}
	actualAddr := ln.Addr().String()
	upstreamURL := "http://" + actualAddr
	srv := startHTTPServer(ln, handler, baseCtx)

	var (
		proc    CloudflaredProcess
		procErr error
	)
	mode := cfg.NormalizedCloudflareMode()
	if mode == domain.CloudflareModeNamed {
		if p.secrets == nil {
			stopHTTPServer(ctx, srv, ln)
			return BoundEndpoint{}, fmt.Errorf("%w: OS Keychain store unavailable for Cloudflare Named Tunnel token", domain.ErrInvalidConfig)
		}
		tok, terr := p.secrets.GetTunnelToken(ctx)
		if terr != nil || strings.TrimSpace(tok) == "" {
			stopHTTPServer(ctx, srv, ln)
			return BoundEndpoint{}, fmt.Errorf("%w: Cloudflare Named Tunnel token not found in OS Keychain", domain.ErrInvalidConfig)
		}
		proc, procErr = p.runner.StartNamedTunnel(ctx, info.BinaryPath, tok, dec.AccessHost)
	} else {
		proc, procErr = p.runner.StartQuickTunnel(ctx, info.BinaryPath, upstreamURL)
	}
	if procErr != nil {
		stopHTTPServer(ctx, srv, ln)
		return BoundEndpoint{}, procErr
	}

	pubURL := strings.TrimRight(strings.TrimSpace(proc.PublicURL()), "/")
	accessHost := dec.AccessHost
	if parsed, perr := url.Parse(pubURL); perr == nil && parsed.Hostname() != "" {
		accessHost = parsed.Hostname()
	}

	return BoundEndpoint{
		Provider:   domain.ProviderCloudflare,
		ListenAddr: actualAddr,
		AccessHost: accessHost,
		AccessURL:  pubURL,
		HTTPSURL:   pubURL,
		IsHTTPS:    strings.HasPrefix(strings.ToLower(pubURL), "https://"),
		Stop: func(stopCtx context.Context) error {
			_ = proc.Stop(stopCtx)
			stopHTTPServer(stopCtx, srv, ln)
			return nil
		},
	}, nil
}
