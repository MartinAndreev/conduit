// Package updates checks GitHub for a newer Conduit and replaces the running
// copy when a person asks for it.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

const (
	DefaultFirstCheck = 20 * time.Second
	DefaultCheckEvery = 6 * time.Hour

	settingsFile = "updates-config.json"
	resultFile   = "update-result.json"
	newsFile     = "whats-new.json"

	progressEvery = 250 * time.Millisecond
	closeTimeout  = 3 * time.Second
)

// Config has the facts about the running copy and what an update needs from the daemon.
type Config struct {
	Version      string
	Development  bool
	SourceTime   time.Time
	Installation domain.Installation
	DataDir      string
	Daemon       updatesinfra.DaemonStart
	GitHub       *updatesinfra.GitHub
	// StartHelper returns when the helper waits for the daemon to end.
	StartHelper func(context.Context, updatesinfra.Area) error
	// StopDaemon begins the orderly shutdown and does not wait for it.
	StopDaemon func()

	RunningTurns  func() int
	OpenTerminals func() int
	PublishLive   func(kind string, payload any)

	FirstCheck time.Duration
	CheckEvery time.Duration
	Now        func() time.Time
}

// Offer is a newer version that the user can have.
type Offer struct {
	Version     string    `json:"version"`
	Notes       string    `json:"notes"`
	PageURL     string    `json:"page_url"`
	PublishedAt time.Time `json:"published_at"`
	Size        int64     `json:"size"`
	// ManualReason is empty when Conduit can install the version by itself.
	ManualReason domain.ManualReason `json:"manual_reason,omitempty"`
}

// Progress is how far the update is.
type Progress struct {
	Phase      domain.Phase   `json:"phase"`
	Downloaded int64          `json:"downloaded"`
	Total      int64          `json:"total"`
	Problem    domain.Problem `json:"problem,omitempty"`
	Detail     string         `json:"detail,omitempty"`
}

// Status is the wire read model of GET /api/v1/updates.
type Status struct {
	CurrentVersion string         `json:"current_version"`
	Development    bool           `json:"development"`
	Automatic      bool           `json:"automatic"`
	Checking       bool           `json:"checking"`
	CheckedAt      *time.Time     `json:"checked_at,omitempty"`
	CheckProblem   domain.Problem `json:"check_problem,omitempty"`
	Offer          *Offer         `json:"offer,omitempty"`
	Progress       Progress       `json:"progress"`
	RunningTurns   int            `json:"running_turns"`
	OpenTerminals  int            `json:"open_terminals"`
	// SeenNews is the last version whose news the user saw. Empty means none yet.
	SeenNews string `json:"seen_news"`
}

type settings struct {
	Automatic bool `json:"automatic"`
}

// result is what a helper or a repair leaves for the next daemon after a failure.
type result struct {
	Version string         `json:"version"`
	Problem domain.Problem `json:"problem"`
	Detail  string         `json:"detail"`
}

// Service owns the checks and the one update that can run.
type Service struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup
	wake   chan struct{}

	mu           sync.Mutex
	automatic    bool
	seenNews     string
	checking     bool
	checkedAt    *time.Time
	checkProblem domain.Problem
	latest       domain.Release
	etag         string
	progress     Progress
	publishedAt  time.Time
	ready        *readyUpdate
}

// readyUpdate is a checked download that waits for the restart. It keeps the lock,
// so a window that opens meanwhile does not take it for a leftover.
type readyUpdate struct {
	version string
	area    *updatesinfra.LockedArea
}

// NewService reads the settings and the result of the last update. Start begins
// the regular checks.
func NewService(cfg Config) *Service {
	if cfg.GitHub == nil {
		cfg.GitHub = updatesinfra.NewGitHub(nil)
	}
	if cfg.StartHelper == nil {
		cfg.StartHelper = func(ctx context.Context, area updatesinfra.Area) error { return area.StartHelper(ctx) }
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.FirstCheck <= 0 {
		cfg.FirstCheck = DefaultFirstCheck
	}
	if cfg.CheckEvery <= 0 {
		cfg.CheckEvery = DefaultCheckEvery
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{cfg: cfg, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), automatic: true, progress: Progress{Phase: domain.PhaseIdle}}

	var stored settings
	if readJSON(filepath.Join(cfg.DataDir, settingsFile), &stored) == nil {
		s.automatic = stored.Automatic
	}
	var seen news
	if readJSON(filepath.Join(cfg.DataDir, newsFile), &seen) == nil {
		s.seenNews = seen.Seen
	}
	if last, found := takeResult(cfg.DataDir); found {
		s.progress = Progress{Phase: domain.PhaseFailed, Problem: last.Problem, Detail: last.Detail}
	}
	return s
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func takeResult(dataDir string) (result, bool) {
	path := filepath.Join(dataDir, resultFile)
	var last result
	err := readJSON(path, &last)
	if errors.Is(err, fs.ErrNotExist) {
		return last, false
	}
	_ = os.Remove(path)
	return last, err == nil && last.Problem != ""
}

// Start checks shortly after the start and then regularly, while that is on.
func (s *Service) Start() {
	s.work.Go(func() {
		timer := time.NewTimer(s.cfg.FirstCheck)
		defer timer.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-s.wake:
			case <-timer.C:
			}
			if s.isAutomatic() {
				s.Check()
			}
			timer.Reset(s.cfg.CheckEvery)
		}
	})
}

// Close ends the checks and a download, also one that waits for the restart.
func (s *Service) Close() error {
	s.cancel()
	done := make(chan struct{})
	go func() {
		s.work.Wait()
		if ready := s.takeReady(); ready != nil {
			if err := ready.area.Discard(); err != nil {
				slog.Warn("the download of the update stays until the next start", "error", err)
			}
		}
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(closeTimeout):
		return errors.New("an update did not stop in time")
	}
}

func (s *Service) isAutomatic() bool {
	var automatic bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		automatic = s.automatic
		return nil
	})
	return automatic
}

// Status describes the running version, the newer one and the update.
func (s *Service) Status() Status {
	status := Status{CurrentVersion: s.cfg.Version, Development: s.cfg.Development}
	var latest domain.Release
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		status.Automatic = s.automatic
		status.SeenNews = s.seenNews
		status.Checking = s.checking
		status.CheckedAt = s.checkedAt
		status.CheckProblem = s.checkProblem
		status.Progress = s.progress
		latest = s.latest
		return nil
	})
	if s.cfg.RunningTurns != nil {
		status.RunningTurns = s.cfg.RunningTurns()
	}
	if s.cfg.OpenTerminals != nil {
		status.OpenTerminals = s.cfg.OpenTerminals()
	}
	status.Offer = s.offer(latest)
	return status
}

func (s *Service) offer(latest domain.Release) *Offer {
	name := rules.AssetName(latest.Version, runtime.GOOS, runtime.GOARCH)
	decision := rules.DecideOffer(rules.OfferFacts{
		Current: s.cfg.Version, Development: s.cfg.Development, SourceTime: s.cfg.SourceTime,
		Release: latest, AssetName: name, Now: s.cfg.Now(),
	})
	if decision.Kind != rules.OfferNewer {
		return nil
	}
	asset, hasPackage := latest.Asset(name)
	self := rules.DecideSelfUpdate(rules.SelfUpdateFacts{
		Development:   s.cfg.Development,
		OS:            runtime.GOOS,
		Installation:  s.cfg.Installation,
		Writable:      updatesinfra.Writable(s.cfg.Installation),
		HasPackage:    hasPackage,
		WindowOpen:    updatesinfra.WindowOpen(s.cfg.Installation),
		CanOpenWindow: updatesinfra.CanOpenWindow(),
	})
	return &Offer{
		Version: latest.Version, Notes: latest.Notes, PageURL: latest.PageURL, PublishedAt: latest.PublishedAt,
		Size: asset.Size, ManualReason: self.Manual,
	}
}

// Check asks GitHub now. A failure is in the status, not an error, because being
// offline is normal. It goes on when the one who asked leaves.
func (s *Service) Check() Status {
	start, etag := false, ""
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.checking || isBusy(s.progress.Phase) {
			return nil
		}
		start, etag = true, s.etag
		s.checking = true
		return nil
	})
	if !start {
		return s.Status()
	}
	s.publish()
	latest, err := s.cfg.GitHub.Latest(s.ctx, etag)
	if err != nil {
		slog.Info("check for a new version failed", "problem", domain.ProblemOf(err), "error", err)
	}
	now := s.cfg.Now()
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.checking = false
		s.checkedAt = &now
		if err != nil {
			s.checkProblem = domain.ProblemOf(err)
			return nil
		}
		s.checkProblem = ""
		if !latest.Unchanged && !isBusy(s.progress.Phase) {
			s.latest, s.etag = latest.Release, latest.ETag
		}
		return nil
	})
	s.publish()
	return s.Status()
}

// SetAutomatic turns the regular checks on or off.
func (s *Service) SetAutomatic(automatic bool) (Status, error) {
	if err := updatesinfra.WriteJSON(filepath.Join(s.cfg.DataDir, settingsFile), settings{Automatic: automatic}); err != nil {
		return Status{}, err
	}
	turnedOn := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		turnedOn = automatic && !s.automatic
		s.automatic = automatic
		return nil
	})
	if turnedOn {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	s.publish()
	return s.Status(), nil
}

func isBusy(phase domain.Phase) bool { return phase != domain.PhaseIdle && phase != domain.PhaseFailed }

// Install downloads and checks the version that the user saw. It returns at once;
// the status has the progress, and Restart does the rest.
func (s *Service) Install(version string) (Status, error) {
	offered := s.Status().Offer
	if offered == nil || offered.Version != version {
		return Status{}, domain.ErrNotOffered
	}
	if offered.ManualReason != "" {
		return Status{}, domain.ErrManualOnly
	}
	var release domain.Release
	err := lockscope.WithMutexLock(&s.mu, func() error {
		switch {
		case s.ctx.Err() != nil:
			return s.ctx.Err()
		case isBusy(s.progress.Phase):
			return domain.ErrInProgress
		case s.latest.Version != version:
			return domain.ErrNotOffered
		}
		release = s.latest
		s.progress = Progress{Phase: domain.PhaseDownloading, Total: offered.Size}
		s.work.Go(func() { s.install(release) })
		return nil
	})
	if err != nil {
		return Status{}, err
	}
	s.publish()
	return s.Status(), nil
}

// install prepares the new version while everything still runs.
func (s *Service) install(release domain.Release) {
	slog.Info("update started", "from", s.cfg.Version, "to", release.Version)
	locked, err := s.prepare(updatesinfra.AreaOf(s.cfg.Installation), release)
	if err != nil {
		s.fail(release.Version, err)
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.ready = &readyUpdate{version: release.Version, area: locked}
		return nil
	})
	slog.Info("update is ready and waits for the restart", "to", release.Version)
	s.setProgress(Progress{Phase: domain.PhaseReady})
}

func (s *Service) fail(version string, err error) {
	err = updatesinfra.StepError(err)
	slog.Warn("update failed", "to", version, "problem", domain.ProblemOf(err), "error", err)
	s.setProgress(Progress{Phase: domain.PhaseFailed, Problem: domain.ProblemOf(err), Detail: err.Error()})
}

func (s *Service) takeReady() *readyUpdate {
	var ready *readyUpdate
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		ready, s.ready = s.ready, nil
		return nil
	})
	return ready
}

// Restart installs the downloaded version. It returns at once, and then this
// daemon ends.
func (s *Service) Restart(version string) (Status, error) {
	err := lockscope.WithMutexLock(&s.mu, func() error {
		switch {
		case s.ctx.Err() != nil:
			return s.ctx.Err()
		case s.progress.Phase != domain.PhaseReady || s.ready == nil || s.ready.version != version:
			return domain.ErrNotReady
		}
		ready := s.ready
		s.ready = nil
		s.progress = Progress{Phase: domain.PhaseRestarting}
		s.work.Go(func() { s.handOver(ready) })
		return nil
	})
	if err != nil {
		return Status{}, err
	}
	s.publish()
	return s.Status(), nil
}

// handOver stops the daemon only after the helper has taken over.
func (s *Service) handOver(ready *readyUpdate) {
	ready.area.Unlock()
	area := ready.area.Area
	if err := s.cfg.StartHelper(s.ctx, area); err != nil {
		s.fail(ready.version, errors.Join(err, discardLeftovers(area)))
		return
	}
	slog.Info("the helper has taken over, the daemon stops now", "to", ready.version)
	s.cfg.StopDaemon()
}

// prepare returns the area with the lock, so nobody else touches the download.
func (s *Service) prepare(area updatesinfra.Area, release domain.Release) (*updatesinfra.LockedArea, error) {
	// Leftovers of an update that this process could not finish.
	if err := discardLeftovers(area); err != nil {
		return nil, err
	}
	locked, err := area.Lock()
	if err != nil {
		return nil, err
	}
	err = locked.Prepare(s.ctx, s.cfg.GitHub, updatesinfra.Package{
		Installation: s.cfg.Installation,
		Release:      release,
		AssetName:    rules.AssetName(release.Version, runtime.GOOS, runtime.GOARCH),
		From:         s.cfg.Version,
		Daemon:       s.cfg.Daemon,
	}, func(phase domain.Phase, done, total int64) {
		s.setProgress(Progress{Phase: phase, Downloaded: done, Total: total})
	})
	if err != nil {
		return nil, errors.Join(err, locked.Discard())
	}
	return locked, nil
}

func discardLeftovers(area updatesinfra.Area) error {
	locked, err := area.Lock()
	if err != nil {
		return err
	}
	return locked.DiscardLeftovers()
}

func (s *Service) setProgress(next Progress) {
	publish := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		now := time.Now()
		publish = next.Phase != s.progress.Phase || now.Sub(s.publishedAt) >= progressEvery
		if publish {
			s.publishedAt = now
		}
		s.progress = next
		return nil
	})
	if publish {
		s.publish()
	}
}

// publish sends only the progress. Everybody who listens gets events, also a
// paired phone, and the rest is one request away for those who may read it.
func (s *Service) publish() {
	if s.cfg.PublishLive == nil {
		return
	}
	var progress Progress
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		progress = s.progress
		return nil
	})
	progress.Detail = ""
	s.cfg.PublishLive(domain.EventUpdated, progress)
}
