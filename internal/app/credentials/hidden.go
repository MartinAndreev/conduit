package credentials

import (
	"context"
	"errors"

	domain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
)

// Hidden secrets are entries that Conduit names and fills itself, such as the
// passwords of plugin connections. The list of accounts does not show them.

// SetHidden stores a hidden secret in the OS keychain.
func (s *Service) SetHidden(ctx context.Context, rawID, secret string) error {
	id, err := s.hiddenID(rawID)
	if err != nil {
		return err
	}
	if err := rules.ValidateSecret(secret); err != nil {
		return err
	}
	return rules.SanitizeError(s.store.Set(ctx, id, "", secret), secret)
}

// Hidden reads a hidden secret. It returns ErrNotFound when there is none.
func (s *Service) Hidden(ctx context.Context, rawID string) (string, error) {
	id, err := s.hiddenID(rawID)
	if err != nil {
		return "", err
	}
	_, secret, err := s.store.Get(ctx, id)
	return secret, rules.SanitizeError(err, secret)
}

// DeleteHidden removes a hidden secret. A missing one is not an error.
func (s *Service) DeleteHidden(ctx context.Context, rawID string) error {
	id, err := s.hiddenID(rawID)
	if err != nil {
		return err
	}
	if err := s.store.Delete(ctx, id); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return rules.SanitizeError(err)
	}
	return nil
}

func (s *Service) hiddenID(rawID string) (string, error) {
	if s == nil || s.store == nil {
		return "", domain.ErrUnsupportedPlatform
	}
	return rules.NormalizeProviderID(rawID)
}
