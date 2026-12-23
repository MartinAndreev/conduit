//go:build darwin

package credentialsinfra

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestDarwinKeychainPayloadEncodingHandlesQuotesSpacesAndUnicode(t *testing.T) {
	orig := storedPayload{
		Account: `martin "dev" <m@conduit.bg>`,
		Secret:  `ghp_a"b\c'd$e#f 1234567890`,
	}
	rawJSON, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	encoded := encodedPayloadPrefix + base64.StdEncoding.EncodeToString(rawJSON)

	if gotAccount := decodeStoredPayload(encoded); gotAccount != orig.Account {
		t.Fatalf("account mismatch: got %q want %q", gotAccount, orig.Account)
	}
	if gotSecret := extractStoredSecret(encoded); gotSecret != orig.Secret {
		t.Fatalf("secret mismatch: got %q want %q", gotSecret, orig.Secret)
	}

	// Legacy JSON format remains readable
	if gotSecret := extractStoredSecret(string(rawJSON)); gotSecret != orig.Secret {
		t.Fatalf("legacy json decode mismatch: got %q want %q", gotSecret, orig.Secret)
	}
	// Raw secret fallback remains readable
	if gotSecret := extractStoredSecret("plain_token_123456"); gotSecret != "plain_token_123456" {
		t.Fatalf("raw secret fallback mismatch: got %q", gotSecret)
	}
}
