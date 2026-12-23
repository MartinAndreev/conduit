// Package visuals owns the application-layer persistence and creation service
// for inline chat visuals rendered via Conduit's MCP server.
package visuals

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/visuals"
)

const (
	// EventVisualCreated is broadcast when a bot publishes an inline visual.
	EventVisualCreated = "visual.created"
)

var (
	// ErrNotFound reports that no inline visual exists for the requested ID.
	ErrNotFound = errors.New("inline visual not found")
	// ErrInvalidVisual reports that the visual failed domain validation.
	ErrInvalidVisual = errors.New("invalid inline visual")
)

// Config configures the inline chat visuals application service.
type Config struct {
	DataDir     string
	PublishLive func(kind string, payload any)
	Now         func() time.Time
}

// CreateRequest contains parameters for publishing a new inline chat visual.
type CreateRequest struct {
	ProjectID    string
	ThreadID     string
	BotID        string
	WorkspaceDir string
	Title        string
	Kind         domain.Kind
	HTML         string
	FilePath     string
}

// Service stores and serves inline HTML visuals with durable disk persistence
// under <DataDir>/visuals/<id>.json and an in-memory read cache.
type Service struct {
	storageDir  string
	publishLive func(kind string, payload any)
	now         func() time.Time

	mu    sync.Mutex
	cache map[string]domain.Visual
}

// NewService creates a visuals Service rooted at cfg.DataDir/visuals.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	storageDir := ""
	if strings.TrimSpace(cfg.DataDir) != "" {
		storageDir = filepath.Join(cfg.DataDir, "visuals")
	}
	return &Service{
		storageDir:  storageDir,
		publishLive: cfg.PublishLive,
		now:         nowFn,
		cache:       make(map[string]domain.Visual),
	}
}

// Create validates, safely inlines workspace-local images, persists, and returns
// a new inline visual artifact.
func (s *Service) Create(ctx context.Context, req CreateRequest) (domain.Visual, error) {
	if err := ctx.Err(); err != nil {
		return domain.Visual{}, err
	}

	rawHTML := req.HTML
	if strings.TrimSpace(rawHTML) == "" && strings.TrimSpace(req.FilePath) != "" {
		loaded, err := loadWorkspaceHTMLFile(req.WorkspaceDir, req.FilePath)
		if err != nil {
			return domain.Visual{}, fmt.Errorf("%w: %v", ErrInvalidVisual, err)
		}
		rawHTML = loaded
	}

	dec := domain.ValidateCreateInput(domain.CreateInput{
		Title: req.Title,
		Kind:  req.Kind,
		HTML:  rawHTML,
	})
	if dec.Kind != domain.ValidationValid {
		return domain.Visual{}, fmt.Errorf("%w: %s", ErrInvalidVisual, dec.Reason)
	}

	staticLinks := domain.ExtractStaticHTTPURLs(rawHTML)
	processedHTML, hasLocalImages := InlineLocalImages(rawHTML, req.WorkspaceDir)

	id, err := newVisualID()
	if err != nil {
		return domain.Visual{}, fmt.Errorf("generate visual id: %w", err)
	}
	revSum := sha256.Sum256([]byte(processedHTML))
	vis := domain.Visual{
		ID:             id,
		Revision:       hex.EncodeToString(revSum[:16]),
		ProjectID:      strings.TrimSpace(req.ProjectID),
		ThreadID:       strings.TrimSpace(req.ThreadID),
		BotID:          strings.TrimSpace(req.BotID),
		Title:          dec.NormalizedTitle,
		Kind:           dec.NormalizedKind,
		HTML:           processedHTML,
		HasLocalImages: hasLocalImages,
		StaticLinks:    staticLinks,
		SizeBytes:      len(processedHTML),
		CreatedAt:      s.now().UTC(),
	}

	if err := s.persist(vis); err != nil {
		return domain.Visual{}, err
	}

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.cache[vis.ID] = vis
		return nil
	})

	if s.publishLive != nil {
		s.publishLive(EventVisualCreated, map[string]any{
			"id":               vis.ID,
			"revision":         vis.Revision,
			"project_id":       vis.ProjectID,
			"thread_id":        vis.ThreadID,
			"bot_id":           vis.BotID,
			"title":            vis.Title,
			"kind":             vis.Kind,
			"has_local_images": vis.HasLocalImages,
			"size_bytes":       vis.SizeBytes,
			"created_at":       vis.CreatedAt,
		})
	}
	return vis, nil
}

// Get fetches one visual by ID from memory or disk.
func (s *Service) Get(ctx context.Context, id string) (domain.Visual, error) {
	if err := ctx.Err(); err != nil {
		return domain.Visual{}, err
	}
	cleanID := strings.TrimSpace(id)
	if !domain.IsValidID(cleanID) {
		return domain.Visual{}, ErrNotFound
	}

	var cached domain.Visual
	var ok bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cached, ok = s.cache[cleanID]
		return nil
	})
	if ok {
		return cached, nil
	}

	if s.storageDir == "" {
		return domain.Visual{}, ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(s.storageDir, cleanID+".json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.Visual{}, ErrNotFound
		}
		return domain.Visual{}, fmt.Errorf("read visual %s: %w", cleanID, err)
	}
	var vis domain.Visual
	if err := json.Unmarshal(data, &vis); err != nil {
		return domain.Visual{}, fmt.Errorf("decode visual %s: %w", cleanID, err)
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.cache[vis.ID] = vis
		return nil
	})
	return vis, nil
}

func (s *Service) persist(vis domain.Visual) error {
	if s.storageDir == "" {
		return nil
	}
	if err := os.MkdirAll(s.storageDir, 0o700); err != nil {
		return fmt.Errorf("create visuals directory: %w", err)
	}
	raw, err := json.Marshal(vis)
	if err != nil {
		return fmt.Errorf("encode visual: %w", err)
	}
	target := filepath.Join(s.storageDir, vis.ID+".json")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write visual temp file: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit visual file: %w", err)
	}
	return nil
}

func newVisualID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "vis_" + hex.EncodeToString(b[:]), nil
}

func loadWorkspaceHTMLFile(workspaceDir, filePath string) (string, error) {
	if strings.TrimSpace(workspaceDir) == "" {
		return "", errors.New("file_path requires a workspace directory; pass html directly instead")
	}
	wsReal, err := filepath.EvalSymlinks(workspaceDir)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}
	wsAbs, err := filepath.Abs(wsReal)
	if err != nil {
		return "", fmt.Errorf("resolve workspace abs path: %w", err)
	}
	resolved, ok := resolveContainedPath(wsAbs, filePath)
	if !ok {
		return "", errors.New("file_path must point to an existing file inside the workspace")
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		return "", errors.New("file_path must be a readable file")
	}
	if info.Size() > domain.MaxHTMLBytes {
		return "", fmt.Errorf("file_path exceeds %d byte limit", domain.MaxHTMLBytes)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", fmt.Errorf("read file_path: %w", err)
	}
	return string(data), nil
}
