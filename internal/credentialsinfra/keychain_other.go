//go:build !darwin && !windows && !linux

package credentialsinfra

import (
	"context"

	"github.com/MartinAndreev/conduit/internal/credentials"
)

// OSKeychainStore is a fallback stub for unsupported operating systems.
type OSKeychainStore struct{}

func NewOSKeychainStore() *OSKeychainStore {
	return &OSKeychainStore{}
}

func (s *OSKeychainStore) BackendName() string {
	return "Unsupported OS Keychain"
}

func (s *OSKeychainStore) Get(context.Context, string) (string, string, error) {
	return "", "", credentials.ErrUnsupportedPlatform
}

func (s *OSKeychainStore) Set(context.Context, string, string, string) error {
	return credentials.ErrUnsupportedPlatform
}

func (s *OSKeychainStore) Delete(context.Context, string) error {
	return credentials.ErrUnsupportedPlatform
}
