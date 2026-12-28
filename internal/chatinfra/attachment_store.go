// Package chatinfra implements local filesystem blob storage for chat
// attachments under ~/.conduit/attachments/ with bounded sizes, atomic
// write-sync-close publication, and symlink-escape rejection.
package chatinfra

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/chat"
)

// AttachmentStore implements chat.AttachmentBlobStore rooted at DataDir/attachments.
type AttachmentStore struct {
	DataDir string
	// MaxBytes bounds any single saved blob (defaults to chat.DefaultMaxImageBytes).
	MaxBytes int64
}

var _ chat.AttachmentBlobStore = AttachmentStore{}

// NewAttachmentStore constructs a bounded local attachment store under dataDir.
func NewAttachmentStore(dataDir string) AttachmentStore {
	return AttachmentStore{
		DataDir:  filepath.Clean(dataDir),
		MaxBytes: chat.DefaultMaxImageBytes,
	}
}

func (s AttachmentStore) rootDir() (string, error) {
	if strings.TrimSpace(s.DataDir) == "" || !filepath.IsAbs(s.DataDir) {
		return "", fmt.Errorf("%w: attachment store data directory must be an absolute path", chat.ErrInvalidRequest)
	}
	return filepath.Join(s.DataDir, "attachments"), nil
}

func (s AttachmentStore) maxBytes() int64 {
	if s.MaxBytes > 0 {
		return s.MaxBytes
	}
	return chat.DefaultMaxImageBytes
}

// Save atomically writes attachment bytes to <DataDir>/attachments/<id>-<safeName>
// after enforcing size bounds and symlink-safe directory containment.
func (s AttachmentStore) Save(ctx context.Context, attachmentID, fileName string, data []byte) (chat.StoredBlob, error) {
	if err := ctx.Err(); err != nil {
		return chat.StoredBlob{}, err
	}
	idSeg := sanitizeSegment(attachmentID)
	if idSeg == "" {
		return chat.StoredBlob{}, fmt.Errorf("%w: invalid attachment id", chat.ErrInvalidRequest)
	}
	maxLen := s.maxBytes()
	if int64(len(data)) > maxLen {
		return chat.StoredBlob{}, fmt.Errorf("%w: %d bytes exceeds store limit of %d bytes", chat.ErrAttachmentTooLarge, len(data), maxLen)
	}

	root, err := s.rootDir()
	if err != nil {
		return chat.StoredBlob{}, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return chat.StoredBlob{}, fmt.Errorf("create attachments directory: %w", err)
	}
	canonRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return chat.StoredBlob{}, fmt.Errorf("resolve attachments root: %w", err)
	}

	safeName := sanitizeFileName(fileName)
	targetPath := filepath.Join(canonRoot, idSeg+"-"+safeName)
	if err := ensureWithinRoot(canonRoot, targetPath); err != nil {
		return chat.StoredBlob{}, err
	}

	if err := writeFileAtomically(targetPath, data); err != nil {
		return chat.StoredBlob{}, err
	}

	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(targetPath)}).String()
	return chat.StoredBlob{
		StorageURI:  uri,
		SizeBytes:   int64(len(data)),
		ContentHash: chat.ContentHash(data),
	}, nil
}

// Read loads a stored attachment payload strictly within the attachments root
// and bounded by maxBytes.
func (s AttachmentStore) Read(ctx context.Context, storageURI string, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targetPath, err := s.resolveOwnedPath(storageURI)
	if err != nil {
		return nil, err
	}
	if maxBytes <= 0 {
		maxBytes = s.maxBytes()
	}

	f, err := os.Open(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: attachment blob missing", chat.ErrNotFound)
		}
		return nil, fmt.Errorf("open attachment blob: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat attachment blob: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: attachment path is not a regular file", chat.ErrInvalidRequest)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read attachment blob: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: attachment exceeds read bound of %d bytes", chat.ErrAttachmentTooLarge, maxBytes)
	}
	return data, nil
}

// Delete removes an owned attachment blob if present.
func (s AttachmentStore) Delete(ctx context.Context, storageURI string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	targetPath, err := s.resolveOwnedPath(storageURI)
	if err != nil {
		return err
	}
	if err := os.Remove(targetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete attachment blob: %w", err)
	}
	return nil
}

func (s AttachmentStore) resolveOwnedPath(storageURI string) (string, error) {
	root, err := s.rootDir()
	if err != nil {
		return "", err
	}
	canonRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: attachment root does not exist", chat.ErrNotFound)
		}
		return "", fmt.Errorf("resolve attachment root: %w", err)
	}
	u, err := url.Parse(strings.TrimSpace(storageURI))
	if err != nil || u.Scheme != "file" || u.Path == "" {
		return "", fmt.Errorf("%w: invalid attachment storage URI %q", chat.ErrInvalidRequest, storageURI)
	}
	rawPath := filepath.Clean(filepath.FromSlash(u.Path))
	if err := ensureWithinRoot(canonRoot, rawPath); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(rawPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: attachment blob not found", chat.ErrNotFound)
		}
		return "", fmt.Errorf("resolve attachment path: %w", err)
	}
	if err := ensureWithinRoot(canonRoot, resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

func ensureWithinRoot(canonRoot, target string) error {
	rel, err := filepath.Rel(canonRoot, target)
	if err != nil {
		return fmt.Errorf("%w: path escapes attachments root", chat.ErrInvalidRequest)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: path escapes attachments root", chat.ErrInvalidRequest)
	}
	return nil
}

func writeFileAtomically(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".conduit-att-*")
	if err != nil {
		return fmt.Errorf("create temp attachment file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp attachment file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp attachment file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp attachment file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp attachment file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("publish attachment file: %w", err)
	}
	cleanupTmp = false
	return nil
}

func sanitizeSegment(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 128 {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func sanitizeFileName(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == ".." || base == string(os.PathSeparator) {
		return "attachment.bin"
	}
	var b strings.Builder
	for i := 0; i < len(base) && b.Len() < 96; i++ {
		c := base[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "attachment.bin"
	}
	return out
}
