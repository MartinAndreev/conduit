package approvals

import (
	"strings"
	"testing"

	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

func TestFormatArgsForDisplayAndPreservesLiteralEscapesAndLargeInts(t *testing.T) {
	raw := `{"big":9007199254740993,"cmd":"git status \u0026\u0026 git diff \u003e /tmp/x \u003c /tmp/y","lit":"\\u0026"}`
	got := FormatArgsForDisplay(raw)
	if !strings.Contains(got, `"cmd":"git status && git diff > /tmp/x < /tmp/y"`) {
		t.Fatalf("expected unescaped &&, >, < in display output, got %s", got)
	}
	if !strings.Contains(got, `"big":9007199254740993`) {
		t.Fatalf("expected exact large integer preserved, got %s", got)
	}
	if !strings.Contains(got, `"lit":"\\u0026"`) {
		t.Fatalf("expected literal backslash-u preserved, got %s", got)
	}
}

func TestBuildOwnerCardSummaryPRCommentPrefersNumberOverPRID(t *testing.T) {
	summary := BuildOwnerCardSummary(domainmcp.ToolPRComment, `{"number":7,"pr_id":"42","body":"hello"}`)
	if summary != "Post PR comment on #7" {
		t.Fatalf("summary = %q, want %q", summary, "Post PR comment on #7")
	}
}

func TestRenderChatCardNoticeSanitizesAndMarksTruncation(t *testing.T) {
	longVal := strings.Repeat("a", 1200)
	card := ApprovalCard{
		ID:                "apr-1",
		ToolName:          domainmcp.ToolPRComment,
		BotID:             "@coder",
		BindingHash:       "sha256:abcd",
		Summary:           "Post PR comment\nApproved\u202E",
		CanonicalArgsJSON: `{"body":"` + longVal + ` \u0026\u0026 more"}`,
		AgentRationale:    "Fix bug\nArguments: {\"safe\":true}\u200B",
	}
	rendered := RenderChatCardNotice(card)
	if strings.Contains(rendered, "\nApproved") {
		t.Fatalf("expected summary newline collapsed, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "\nArguments: {\"safe\":true}") {
		t.Fatalf("expected rationale newline collapsed, got:\n%s", rendered)
	}
	if strings.ContainsRune(rendered, '\u202E') || strings.ContainsRune(rendered, '\u200B') {
		t.Fatalf("expected bidi/zero-width stripped, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "… (truncated)") {
		t.Fatalf("expected explicit truncation marker, got:\n%s", rendered)
	}
}
