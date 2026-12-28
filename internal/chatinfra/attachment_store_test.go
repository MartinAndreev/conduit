package chatinfra

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/MartinAndreev/conduit/internal/chat"
)

func TestAttachmentStore_SaveReadDeleteAndBounds(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := NewAttachmentStore(dir)
	store.MaxBytes = 1024

	payload := []byte("hello attachment content")
	blob, err := store.Save(ctx, "att_1", "../../evil/report.txt", payload)
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if blob.SizeBytes != int64(len(payload)) {
		t.Fatalf("SizeBytes = %d, want %d", blob.SizeBytes, len(payload))
	}
	if blob.ContentHash != chat.ContentHash(payload) {
		t.Fatalf("ContentHash = %q, want %q", blob.ContentHash, chat.ContentHash(payload))
	}

	got, err := store.Read(ctx, blob.StorageURI, 1024)
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("Read = %q, want %q", string(got), string(payload))
	}

	// Rejects oversized Save.
	if _, err := store.Save(ctx, "att_big", "big.bin", make([]byte, 1025)); !errors.Is(err, chat.ErrAttachmentTooLarge) {
		t.Fatalf("expected ErrAttachmentTooLarge on Save, got %v", err)
	}

	// Rejects oversized Read.
	if _, err := store.Read(ctx, blob.StorageURI, 5); !errors.Is(err, chat.ErrAttachmentTooLarge) {
		t.Fatalf("expected ErrAttachmentTooLarge on Read, got %v", err)
	}

	// Rejects path outside attachments root.
	outside := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(outside)}).String()
	if _, err := store.Read(ctx, outsideURI, 1024); !errors.Is(err, chat.ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest for path escape, got %v", err)
	}

	// Delete removes blob cleanly.
	if err := store.Delete(ctx, blob.StorageURI); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := store.Read(ctx, blob.StorageURI, 1024); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after Delete, got %v", err)
	}
}
