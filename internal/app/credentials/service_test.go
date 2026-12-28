package credentials

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	domain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentialsinfra"
)

type fakeCLIProbe struct {
	sessions map[string]domain.CLISessionInfo
}

func (f fakeCLIProbe) Probe(_ context.Context, provider string) (domain.CLISessionInfo, error) {
	return f.sessions[provider], nil
}

func TestKeychainPrecedenceCLISessionReuseAndRedaction(t *testing.T) {
	ctx := context.Background()
	store := credentialsinfra.NewMemoryStore()
	ghSecret := "gho_cliReusedSessionToken999999"
	explicitGH := "ghp_explicitKeychainToken123456"
	linearSecret := "lin_api_secretLinearToken777777"

	svc := NewService(Config{
		Store: store,
		CLIProbe: fakeCLIProbe{
			sessions: map[string]domain.CLISessionInfo{
				"github": {
					Tool:          "gh",
					Authenticated: true,
					Account:       "martin",
					Host:          "github.com",
					Token:         ghSecret,
				},
			},
		},
	})

	// 1. Before saving explicit GitHub token, gh CLI session is reused automatically.
	desc, err := svc.GetStatus(ctx, "github")
	if err != nil {
		t.Fatalf("GetStatus(github): %v", err)
	}
	if !desc.Configured || desc.Source != domain.SourceCLISession || !desc.CLIReusable {
		t.Fatalf("expected reusable cli_session for github, got %+v", desc)
	}
	resolved, err := svc.ResolveSecret(ctx, "github")
	if err != nil || resolved.Secret != ghSecret || resolved.Source != domain.SourceCLISession {
		t.Fatalf("expected resolved CLI token, got %+v, err=%v", resolved, err)
	}

	// 2. Saving explicit OS Keychain tokens overrides CLI session and never leaks raw tokens in JSON.
	if _, err := svc.SaveToken(ctx, "github", "martin-pat", explicitGH); err != nil {
		t.Fatalf("SaveToken(github): %v", err)
	}
	if _, err := svc.SaveToken(ctx, "linear", "martin@conduit", linearSecret); err != nil {
		t.Fatalf("SaveToken(linear): %v", err)
	}

	resolved, err = svc.ResolveSecret(ctx, "github")
	if err != nil || resolved.Secret != explicitGH || resolved.Source != domain.SourceOSKeychain {
		t.Fatalf("expected OS Keychain precedence, got %+v, err=%v", resolved, err)
	}

	list, err := svc.ListStatus(ctx)
	if err != nil {
		t.Fatalf("ListStatus: %v", err)
	}
	rawJSON, err := json.Marshal(list)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	serialized := string(rawJSON)
	for _, secret := range []string{ghSecret, explicitGH, linearSecret} {
		if strings.Contains(serialized, secret) {
			t.Fatalf("ListStatus JSON leaked plaintext secret %q: %s", secret, serialized)
		}
	}

	// 3. Deleting the explicit GitHub token falls back cleanly to gh CLI session.
	afterDelete, err := svc.DeleteToken(ctx, "github")
	if err != nil {
		t.Fatalf("DeleteToken(github): %v", err)
	}
	if afterDelete.Source != domain.SourceCLISession || !afterDelete.Configured {
		t.Fatalf("expected fallback to cli_session after delete, got %+v", afterDelete)
	}
}
