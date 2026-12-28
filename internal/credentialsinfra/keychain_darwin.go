//go:build darwin

package credentialsinfra

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
)

const (
	defaultKeychainService = "io.conduit.credentials"
	encodedPayloadPrefix   = "v1:"
)

type storedPayload struct {
	Account string `json:"account,omitempty"`
	Secret  string `json:"secret"`
}

// OSKeychainStore stores credentials in macOS Keychain via `/usr/bin/security`.
// Payloads are base64-encoded (`v1:<b64>`) and passed via `security -i` stdin so
// tokens never appear in `argv` / `ps`, never break interactive quoting on quotes
// or special characters, and never trigger macOS Keychain hex-encoding.
type OSKeychainStore struct {
	Service string
}

// NewOSKeychainStore returns the native macOS Keychain credential store.
func NewOSKeychainStore() *OSKeychainStore {
	return &OSKeychainStore{Service: defaultKeychainService}
}

func (s *OSKeychainStore) serviceName() string {
	if strings.TrimSpace(s.Service) != "" {
		return s.Service
	}
	return defaultKeychainService
}

func (s *OSKeychainStore) BackendName() string {
	return "macOS Keychain"
}

func (s *OSKeychainStore) Get(ctx context.Context, provider string) (string, string, error) {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return "", "", err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", s.serviceName(), "-a", id, "-w")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if isDarwinKeychainNotFound(stderr.String(), err) {
			return "", "", credentials.ErrNotFound
		}
		return "", "", fmt.Errorf("read macOS keychain entry for %s: %w", id, rules.SanitizeError(err))
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return "", "", credentials.ErrNotFound
	}
	return decodeStoredPayload(raw), extractStoredSecret(raw), nil
}

func (s *OSKeychainStore) Set(ctx context.Context, provider string, account string, secret string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	if err := rules.ValidateSecret(secret); err != nil {
		return err
	}
	payloadBytes, err := json.Marshal(storedPayload{
		Account: strings.TrimSpace(account),
		Secret:  strings.TrimSpace(secret),
	})
	if err != nil {
		return err
	}
	encoded := encodedPayloadPrefix + base64.StdEncoding.EncodeToString(payloadBytes)
	// Pure ASCII base64 passed via `security -i` stdin: zero argv leak and zero quoting ambiguity.
	line := fmt.Sprintf("add-generic-password -U -s %s -a %s -w %s\n",
		quoteSecurityArg(s.serviceName()),
		quoteSecurityArg(id),
		encoded,
	)
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(line)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	errText := strings.TrimSpace(stderr.String())
	if runErr != nil {
		msg := errText
		if msg == "" {
			msg = runErr.Error()
		}
		return fmt.Errorf("write macOS keychain entry for %s: %w", id, rules.SanitizeError(errors.New(msg), secret, encoded))
	}
	lowerErr := strings.ToLower(errText)
	if strings.Contains(lowerErr, "security:") || strings.Contains(lowerErr, "errsec") || strings.Contains(lowerErr, "returned ") {
		return fmt.Errorf("write macOS keychain entry for %s: %w", id, rules.SanitizeError(errors.New(errText), secret, encoded))
	}
	return nil
}

func (s *OSKeychainStore) Delete(ctx context.Context, provider string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "delete-generic-password", "-s", s.serviceName(), "-a", id)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if isDarwinKeychainNotFound(stderr.String(), err) {
			return credentials.ErrNotFound
		}
		return fmt.Errorf("delete macOS keychain entry for %s: %w", id, rules.SanitizeError(err))
	}
	return nil
}

func isDarwinKeychainNotFound(stderrText string, err error) bool {
	errText := strings.ToLower(stderrText + " " + err.Error())
	return strings.Contains(errText, "could not be found") ||
		strings.Contains(errText, "secitemnotfound") ||
		strings.Contains(errText, "exit status 44")
}

func decodeStoredPayload(raw string) string {
	if p, ok := parseStoredPayload(raw); ok {
		return p.Account
	}
	return ""
}

func extractStoredSecret(raw string) string {
	if p, ok := parseStoredPayload(raw); ok {
		return p.Secret
	}
	return raw
}

func parseStoredPayload(raw string) (storedPayload, bool) {
	var payload storedPayload
	if strings.HasPrefix(raw, encodedPayloadPrefix) {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(raw, encodedPayloadPrefix))
		if err == nil && json.Unmarshal(decoded, &payload) == nil && payload.Secret != "" {
			return payload, true
		}
	}
	if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &payload) == nil && payload.Secret != "" {
		return payload, true
	}
	return storedPayload{}, false
}

func quoteSecurityArg(v string) string {
	escaped := strings.ReplaceAll(v, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
