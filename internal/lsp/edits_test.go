package lsp

import "testing"

func TestApplyTextEdits(t *testing.T) {
	t.Run("multiple out of order edits", func(t *testing.T) {
		src := "package main\n\nfunc foo() {\n\tfoo()\n}\n"
		edits := []TextEdit{
			{
				Range:   Range{Start: Position{Line: 2, Character: 5}, End: Position{Line: 2, Character: 8}},
				NewText: "barBaz",
			},
			{
				Range:   Range{Start: Position{Line: 3, Character: 1}, End: Position{Line: 3, Character: 4}},
				NewText: "barBaz",
			},
		}
		got := ApplyTextEdits(src, edits)
		want := "package main\n\nfunc barBaz() {\n\tbarBaz()\n}\n"
		if got != want {
			t.Fatalf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("utf16 emoji and cyrillic offsets", func(t *testing.T) {
		// "😀" is 2 UTF-16 code units, " привет " is 8 UTF-16 code units -> total 10 before "old"
		src := "😀 привет old!\n"
		edits := []TextEdit{
			{
				Range:   Range{Start: Position{Line: 0, Character: 10}, End: Position{Line: 0, Character: 13}},
				NewText: "new",
			},
		}
		got := ApplyTextEdits(src, edits)
		want := "😀 привет new!\n"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})

	t.Run("multi-line formatting replacement", func(t *testing.T) {
		src := "line1\n  bad\n\tindent\nline4\n"
		edits := []TextEdit{
			{
				Range:   Range{Start: Position{Line: 1, Character: 0}, End: Position{Line: 3, Character: 0}},
				NewText: "\tgood\n\tindent\n",
			},
		}
		got := ApplyTextEdits(src, edits)
		want := "line1\n\tgood\n\tindent\nline4\n"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})
}
