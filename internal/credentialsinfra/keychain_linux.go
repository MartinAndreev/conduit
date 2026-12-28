//go:build linux

package credentialsinfra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
)

const defaultKeychainService = "io.conduit.credentials"

type storedPayload struct {
	Account string `json:"account,omitempty"`
	Secret  string `json:"secret"`
}

// OSKeychainStore stores credentials in Linux Secret Service (GNOME Keyring /
// KWallet via freedesktop `secret-tool`). Secrets are supplied via stdin.
type OSKeychainStore struct {
	Service string
}

// NewOSKeychainStore returns the native Linux Secret Service credential store.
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
	return "Linux Secret Service"
}

func (s *OSKeychainStore) Get(ctx context.Context, provider string) (string, string, error) {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return "", "", err
	}
	cmd := exec.CommandContext(ctx, "secret-tool", "lookup", "service", s.serviceName(), "provider", id)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", "", errors.New("secret-tool not installed (install libsecret-tools)")
		}
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return "", "", credentials.ErrNotFound
		}
		return "", "", fmt.Errorf("read linux secret-service entry for %s: %w", id, rules.SanitizeError(err))
	}
	raw := strings.TrimSpace(stdout.String())
	if raw == "" {
		return "", "", credentials.ErrNotFound
	}
	var payload storedPayload
	if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &payload) == nil && payload.Secret != "" {
		return payload.Account, payload.Secret, nil
	}
	return "", raw, nil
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
	cmd := exec.CommandContext(ctx, "secret-tool", "store", "--label", "Conduit "+id, "service", s.serviceName(), "provider", id)
	cmd.Stdin = bytes.NewReader(payloadBytes)
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("secret-tool not installed (install libsecret-tools)")
		}
		return fmt.Errorf("write linux secret-service entry for %s: %w", id, rules.SanitizeError(err, secret))
	}
	return nil
}

func (s *OSKeychainStore) Delete(ctx context.Context, provider string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "secret-tool", "clear", "service", s.serviceName(), "provider", id)
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("secret-tool not installed (install libsecret-tools)")
		}
		return fmt.Errorf("delete linux secret-service entry for %s: %w", id, rules.SanitizeError(err))
	}
	return nil
}
