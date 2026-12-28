package rules_test

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/browser/rules"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

func TestNormalizeURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "about:blank", true},
		{"about:blank", "about:blank", true},
		{"localhost:5173", "http://localhost:5173", true},
		{"127.0.0.1:8080/health", "http://127.0.0.1:8080/health", true},
		{"github.com/MartinAndreev/conduit", "https://github.com/MartinAndreev/conduit", true},
		{"https://linear.app", "https://linear.app", true},
		{"file:///etc/passwd", "", false},
		{"javascript:alert(1)", "", false},
		{"chrome://settings", "", false},
		{"data:text/html,hi", "", false},
	}
	for _, tc := range cases {
		got, ok := rules.NormalizeURL(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeURL(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestRedactionOfHeadersURLAndConsole(t *testing.T) {
	policy := redaction.Policy{}

	headers, n := rules.RedactHeaders(map[string]string{
		"Authorization": "Bearer super-secret-jwt",
		"Cookie":        "session=abc123",
		"Content-Type":  "application/json",
		"X-Api-Key":     "sk-1234567890",
	}, policy)
	if n < 3 {
		t.Fatalf("expected >= 3 redacted headers, got %d", n)
	}
	if headers["Authorization"] != "[REDACTED]" || headers["Cookie"] != "[REDACTED]" || headers["X-Api-Key"] != "[REDACTED]" {
		t.Fatalf("sensitive headers were not redacted: %+v", headers)
	}
	if headers["Content-Type"] != "application/json" {
		t.Fatalf("safe header altered: %q", headers["Content-Type"])
	}

	cleanURL, urlCount := rules.RedactURL("https://user:pass@api.example.com/v1?access_token=secret123&page=2", policy)
	if urlCount < 2 {
		t.Fatalf("expected >= 2 URL redactions, got %d (%s)", urlCount, cleanURL)
	}
	if cleanURL == "" || cleanURL == "https://user:pass@api.example.com/v1?access_token=secret123&page=2" {
		t.Fatalf("URL credentials/query not redacted: %s", cleanURL)
	}

	cleanMsg, msgCount := rules.RedactText("failed with key sk-ant-api03-abcdefghijklmnopqrstuvwxyz1234567890", policy)
	if msgCount == 0 || cleanMsg == "failed with key sk-ant-api03-abcdefghijklmnopqrstuvwxyz1234567890" {
		t.Fatalf("console secret not redacted: count=%d text=%q", msgCount, cleanMsg)
	}

	dataURI := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	compactData, _ := rules.RedactURL(dataURI, policy)
	if compactData != "data:image/png;base64,[92 bytes]" {
		t.Fatalf("expected compacted data URI, got %q", compactData)
	}
}
