package rules

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeProviderID(t *testing.T) {
	got, err := NormalizeProviderID("  GitHub ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "github" {
		t.Fatalf("expected github, got %q", got)
	}
	if _, err := NormalizeProviderID("../evil"); err == nil {
		t.Fatal("expected invalid provider id error")
	}
}

func TestMaskSecretNeverLeaksFullToken(t *testing.T) {
	cases := []string{
		"short1",
		"ghp_1234567890abcdef1234567890",
		"lin_api_9876543210fedcba9876",
		"glpat-abcdef1234567890",
	}
	for _, secret := range cases {
		masked := MaskSecret(secret)
		if masked == secret || strings.Contains(masked, secret) {
			t.Fatalf("MaskSecret leaked full secret for %q: %q", secret, masked)
		}
		if !strings.Contains(masked, "••••") {
			t.Fatalf("MaskSecret missing mask characters: %q", masked)
		}
	}
}

func TestRedactSecretsAndSanitizeError(t *testing.T) {
	customSecret := "conduit-super-secret-xyz98765"
	raw := "Authorization: Bearer ghp_1234567890abcdef123456 failed with lin_api_abcdef1234567890 and token=" + customSecret + " and glpat-9876543210abcdef"
	redacted := RedactSecrets(raw, customSecret)
	for _, forbidden := range []string{
		"ghp_1234567890abcdef123456",
		"lin_api_abcdef1234567890",
		"glpat-9876543210abcdef",
		customSecret,
	} {
		if strings.Contains(redacted, forbidden) {
			t.Fatalf("redacted output still contains %q: %q", forbidden, redacted)
		}
	}

	sanitizedErr := SanitizeError(errors.New("upstream rejected ATATT3xFfGF0123456789abcdef with "+customSecret), customSecret)
	if strings.Contains(sanitizedErr.Error(), "ATATT3x") || strings.Contains(sanitizedErr.Error(), customSecret) {
		t.Fatalf("SanitizeError leaked token: %v", sanitizedErr)
	}
}
