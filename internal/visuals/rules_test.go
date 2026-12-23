package visuals

import (
	"strings"
	"testing"
)

func TestValidateCreateInput(t *testing.T) {
	t.Run("accepts valid html and defaults kind", func(t *testing.T) {
		dec := ValidateCreateInput(CreateInput{
			Title: "  System\nArchitecture  ",
			HTML:  "<div>Hello</div>",
		})
		if dec.Kind != ValidationValid {
			t.Fatalf("expected valid, got %+v", dec)
		}
		if dec.NormalizedKind != KindHTML {
			t.Fatalf("expected default kind html, got %q", dec.NormalizedKind)
		}
		if dec.NormalizedTitle != "System Architecture" {
			t.Fatalf("unexpected normalized title %q", dec.NormalizedTitle)
		}
	})

	t.Run("rejects empty title", func(t *testing.T) {
		dec := ValidateCreateInput(CreateInput{Title: "   ", HTML: "<p>x</p>"})
		if dec.Kind != ValidationInvalid || dec.Code != "missing_title" {
			t.Fatalf("expected missing_title, got %+v", dec)
		}
	})

	t.Run("rejects unknown kind", func(t *testing.T) {
		dec := ValidateCreateInput(CreateInput{Title: "Chart", Kind: "video", HTML: "<p>x</p>"})
		if dec.Kind != ValidationInvalid || dec.Code != "invalid_kind" {
			t.Fatalf("expected invalid_kind, got %+v", dec)
		}
	})

	t.Run("rejects NUL bytes and invalid utf8", func(t *testing.T) {
		if dec := ValidateCreateInput(CreateInput{Title: "Bad", HTML: "<div>\x00</div>"}); dec.Code != "invalid_nul_byte" {
			t.Fatalf("expected invalid_nul_byte, got %+v", dec)
		}
		if dec := ValidateCreateInput(CreateInput{Title: "Bad", HTML: string([]byte{0xff, 0xfe})}); dec.Code != "invalid_utf8" {
			t.Fatalf("expected invalid_utf8, got %+v", dec)
		}
	})

	t.Run("rejects oversized html", func(t *testing.T) {
		big := strings.Repeat("a", MaxHTMLBytes+1)
		dec := ValidateCreateInput(CreateInput{Title: "Huge", HTML: big})
		if dec.Kind != ValidationInvalid || dec.Code != "html_too_large" {
			t.Fatalf("expected html_too_large, got %+v", dec)
		}
	})
}

func TestFormatDirectiveAndStaticLinks(t *testing.T) {
	dir := FormatDirective("vis_0123456789abcdef", `Sales "Q4"\nReport`)
	if dir != `::conduit-visual{id="vis_0123456789abcdef" title="Sales \"Q4\"\\nReport"}` {
		t.Fatalf("unexpected directive: %s", dir)
	}
	if !IsValidID("vis_0123456789abcdef") || IsValidID("../escape") {
		t.Fatal("IsValidID validation failed")
	}

	links := ExtractStaticHTTPURLs(`
		<a href="https://example.com/a">A</a>
		<a href='http://localhost:3000/b'>B</a>
		<a href="javascript:alert(1)">Bad</a>
		<a href="https://example.com/a">Dup</a>
	`)
	if len(links) != 2 || links[0] != "https://example.com/a" || links[1] != "http://localhost:3000/b" {
		t.Fatalf("unexpected static links: %+v", links)
	}
}
