package rules

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestDecidePathContainment(t *testing.T) {
	tests := []struct {
		name     string
		facts    PathContainmentFacts
		wantKind PathContainmentKind
		wantNorm string
	}{
		{
			name: "root empty allowed",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: "",
				ResolvedTarget:    testtemp.Abs("/repo/wt"),
			},
			wantKind: PathAllowed,
			wantNorm: "",
		},
		{
			name: "nested relative file allowed",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: "internal/app/main.go",
				ResolvedTarget:    testtemp.Abs("/repo/wt/internal/app/main.go"),
			},
			wantKind: PathAllowed,
			wantNorm: "internal/app/main.go",
		},
		{
			name: "parent traversal denied",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: "../../etc/passwd",
			},
			wantKind: PathTraversal,
		},
		{
			name: "absolute path denied",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: "/etc/passwd",
			},
			wantKind: PathAbsoluteDenied,
		},
		{
			name: "git internal denied",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: ".git/config",
			},
			wantKind: PathInternalDenied,
		},
		{
			name: "symlink escape denied",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: "link.txt",
				ResolvedTarget:    testtemp.Abs("/repo/outside/secret.txt"),
			},
			wantKind: PathSymlinkEscape,
		},
		{
			name: "sibling prefix symlink escape denied",
			facts: PathContainmentFacts{
				CanonicalRoot:     testtemp.Abs("/repo/wt"),
				RequestedRelative: "link.txt",
				ResolvedTarget:    testtemp.Abs("/repo/wt-other/secret.txt"),
			},
			wantKind: PathSymlinkEscape,
		},
		{
			name: "relative root invalid",
			facts: PathContainmentFacts{
				CanonicalRoot:     "relative/path",
				RequestedRelative: "README.md",
			},
			wantKind: PathRootInvalid,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecidePathContainment(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("got kind %q (%s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if tc.wantKind == PathAllowed && got.Normalized != tc.wantNorm {
				t.Fatalf("got normalized %q, want %q", got.Normalized, tc.wantNorm)
			}
		})
	}
}

func TestDecideFilePreview(t *testing.T) {
	if d := DecideFilePreview(FilePreviewFacts{IsRegular: false}); d.Kind != PreviewNotFile {
		t.Fatalf("expected PreviewNotFile, got %v", d)
	}
	if d := DecideFilePreview(FilePreviewFacts{IsRegular: true, SizeBytes: 1024, MaxBytes: 512}); d.Kind != PreviewTooLarge {
		t.Fatalf("expected PreviewTooLarge, got %v", d)
	}
	if d := DecideFilePreview(FilePreviewFacts{IsRegular: true, SizeBytes: 4, Sample: []byte{0x89, 'P', 'N', 0x00}}); d.Kind != PreviewBinary {
		t.Fatalf("expected PreviewBinary, got %v", d)
	}
	if d := DecideFilePreview(FilePreviewFacts{IsRegular: true, SizeBytes: 12, Sample: []byte("package main")}); d.Kind != PreviewText {
		t.Fatalf("expected PreviewText, got %v", d)
	}
}
