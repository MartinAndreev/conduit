package credentialsinfra

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

var (
	ghAccountRe   = regexp.MustCompile(`(?i)logged in to\s+([^\s]+)\s+account\s+([^\s(]+)`)
	glabAccountRe = regexp.MustCompile(`(?i)logged in to\s+([^\s]+)\s+as\s+([^\s(]+)`)
)

type cachedCLIProbe struct {
	info      credentials.CLISessionInfo
	expiresAt time.Time
}

// OSCLISessionProbe inspects locally authenticated `gh` and `glab` sessions so
// Conduit can reuse them without forcing users to duplicate tokens.
type OSCLISessionProbe struct {
	Timeout  time.Duration
	CacheTTL time.Duration

	mu    sync.Mutex
	cache map[string]cachedCLIProbe
}

func NewOSCLISessionProbe() *OSCLISessionProbe {
	return &OSCLISessionProbe{
		Timeout:  2 * time.Second,
		CacheTTL: 15 * time.Second,
		cache:    make(map[string]cachedCLIProbe),
	}
}

func (p *OSCLISessionProbe) Probe(ctx context.Context, provider string) (credentials.CLISessionInfo, error) {
	key := strings.ToLower(strings.TrimSpace(provider))
	if key != "github" && key != "gitlab" {
		return credentials.CLISessionInfo{}, nil
	}
	if p.CacheTTL > 0 {
		var cached cachedCLIProbe
		var hit bool
		_ = lockscope.WithMutexLock(&p.mu, func() error {
			entry, ok := p.cache[key]
			if ok && time.Now().Before(entry.expiresAt) {
				cached = entry
				hit = true
			}
			return nil
		})
		if hit {
			return cached.info, nil
		}
	}

	var info credentials.CLISessionInfo
	var err error
	if key == "github" {
		info, err = p.probeGH(ctx)
	} else {
		info, err = p.probeGLab(ctx)
	}
	if err == nil && p.CacheTTL > 0 {
		_ = lockscope.WithMutexLock(&p.mu, func() error {
			if p.cache == nil {
				p.cache = make(map[string]cachedCLIProbe)
			}
			p.cache[key] = cachedCLIProbe{info: info, expiresAt: time.Now().Add(p.CacheTTL)}
			return nil
		})
	}
	return info, err
}

func (p *OSCLISessionProbe) timeout() time.Duration {
	if p != nil && p.Timeout > 0 {
		return p.Timeout
	}
	return 2 * time.Second
}

func (p *OSCLISessionProbe) probeGH(ctx context.Context) (credentials.CLISessionInfo, error) {
	bin, err := exec.LookPath("gh")
	if err != nil {
		return credentials.CLISessionInfo{Tool: "gh"}, nil
	}
	pctx, cancel := context.WithTimeout(ctx, p.timeout())
	defer cancel()

	tokenCmd := exec.CommandContext(pctx, bin, "auth", "token")
	var tokenOut bytes.Buffer
	tokenCmd.Stdout = &tokenOut
	if err := tokenCmd.Run(); err != nil {
		return credentials.CLISessionInfo{Tool: "gh"}, nil
	}
	token := strings.TrimSpace(tokenOut.String())
	if token == "" {
		return credentials.CLISessionInfo{Tool: "gh"}, nil
	}

	info := credentials.CLISessionInfo{
		Tool:          "gh",
		Authenticated: true,
		Host:          "github.com",
		Token:         token,
	}

	// Best-effort account discovery from `gh auth status` (no network call required).
	statusCtx, statusCancel := context.WithTimeout(ctx, p.timeout())
	defer statusCancel()
	statusCmd := exec.CommandContext(statusCtx, bin, "auth", "status")
	var statusBuf bytes.Buffer
	statusCmd.Stdout = &statusBuf
	statusCmd.Stderr = &statusBuf
	_ = statusCmd.Run()
	if m := ghAccountRe.FindStringSubmatch(statusBuf.String()); len(m) == 3 {
		info.Host = strings.TrimSpace(m[1])
		info.Account = strings.TrimSpace(m[2])
	}
	return info, nil
}

func (p *OSCLISessionProbe) probeGLab(ctx context.Context) (credentials.CLISessionInfo, error) {
	bin, err := exec.LookPath("glab")
	if err != nil {
		return credentials.CLISessionInfo{Tool: "glab"}, nil
	}
	pctx, cancel := context.WithTimeout(ctx, p.timeout())
	defer cancel()

	statusCmd := exec.CommandContext(pctx, bin, "auth", "status")
	var statusBuf bytes.Buffer
	statusCmd.Stdout = &statusBuf
	statusCmd.Stderr = &statusBuf
	if err := statusCmd.Run(); err != nil {
		return credentials.CLISessionInfo{Tool: "glab"}, nil
	}
	info := credentials.CLISessionInfo{
		Tool: "glab",
		Host: "gitlab.com",
	}
	if m := glabAccountRe.FindStringSubmatch(statusBuf.String()); len(m) == 3 {
		info.Host = strings.TrimSpace(m[1])
		info.Account = strings.TrimSpace(m[2])
	}

	tokCtx, tokCancel := context.WithTimeout(ctx, p.timeout())
	defer tokCancel()
	tokCmd := exec.CommandContext(tokCtx, bin, "config", "get", "token")
	var tokOut bytes.Buffer
	tokCmd.Stdout = &tokOut
	if err := tokCmd.Run(); err == nil {
		info.Token = strings.TrimSpace(tokOut.String())
	}
	if info.Token == "" && info.Host != "" {
		hostCtx, hostCancel := context.WithTimeout(ctx, p.timeout())
		defer hostCancel()
		hostCmd := exec.CommandContext(hostCtx, bin, "config", "get", "token", "--host", info.Host)
		var hostOut bytes.Buffer
		hostCmd.Stdout = &hostOut
		if err := hostCmd.Run(); err == nil {
			info.Token = strings.TrimSpace(hostOut.String())
		}
	}
	// Only claim a reusable session when a usable token is actually present.
	info.Authenticated = info.Token != ""
	return info, nil
}
