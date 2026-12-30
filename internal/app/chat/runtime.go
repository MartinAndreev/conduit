// Package chat composes Conduit's application procedures for multi-agent group
// chat, 2-mode Private DM (Thread Private DM + Global Bot Home Chat),
// bot-to-bot loop guards, concurrency bounds, Pause/Stop controls, attachments,
// `/` slash-command resolution, and durable `/compact` checkpoints.
package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

type threadKey struct {
	projectID string
	threadID  string
}

type activeRun struct {
	key            threadKey
	conversationID string
	botID          bots.BotID
	cancel         context.CancelFunc
}

// GlobalPauseState describes the daemon-wide Pause/Stop state for chat turns.
type GlobalPauseState struct {
	Paused       bool       `json:"paused"`
	Reason       string     `json:"reason,omitempty"`
	PausedAt     *time.Time `json:"paused_at,omitempty"`
	ActiveGlobal int        `json:"active_global_bots"`
	MaxGlobal    int        `json:"max_concurrent_global"`
}

// RuntimeController owns live per-thread and global active-bot concurrency
// accounting and immediate Pause/Stop turn cancellation. All synchronous state
// transitions use internal/lockscope.WithMutexLock; cancellations run outside
// the mutex.
type RuntimeController struct {
	mu                sync.Mutex
	maxGlobal         int
	globalPaused      bool
	globalPauseReason string
	globalPausedAt    *time.Time
	activeGlobal      int
	activePerThread   map[threadKey]int
	activeRuns        map[uint64]*activeRun
	threadLocks       map[threadKey]*sync.Mutex
	nextRunSeq        uint64
	notify            chan struct{}
	wg                sync.WaitGroup
}

// NewRuntimeController constructs a RuntimeController with the given global
// active-bot concurrency ceiling (defaults to domain.DefaultMaxConcurrentGlobal).
func NewRuntimeController(maxConcurrentGlobal int) *RuntimeController {
	if maxConcurrentGlobal <= 0 {
		maxConcurrentGlobal = domain.DefaultMaxConcurrentGlobal
	}
	return &RuntimeController{
		maxGlobal:       maxConcurrentGlobal,
		activePerThread: make(map[threadKey]int),
		activeRuns:      make(map[uint64]*activeRun),
		threadLocks:     make(map[threadKey]*sync.Mutex),
		notify:          make(chan struct{}),
	}
}

// WithThreadSettingsLock serializes short read->decide->persist transitions on
// one thread's ThreadSettings (hop counts, pause state, settings updates) so
// concurrent bots or pause controls cannot lose updates. Must NOT wrap long I/O
// such as harness turn execution.
func (c *RuntimeController) WithThreadSettingsLock(projectID, threadID string, fn func() error) error {
	key := threadKey{projectID: strings.TrimSpace(projectID), threadID: strings.TrimSpace(threadID)}
	var tmu *sync.Mutex
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if c.threadLocks == nil {
			c.threadLocks = make(map[threadKey]*sync.Mutex)
		}
		var ok bool
		tmu, ok = c.threadLocks[key]
		if !ok {
			tmu = &sync.Mutex{}
			c.threadLocks[key] = tmu
		}
		return nil
	})
	return lockscope.WithMutexLock(tmu, fn)
}

// GlobalState returns a snapshot of the global pause and concurrency state.
func (c *RuntimeController) GlobalState() GlobalPauseState {
	var out GlobalPauseState
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		var pausedAt *time.Time
		if c.globalPausedAt != nil {
			t := *c.globalPausedAt
			pausedAt = &t
		}
		out = GlobalPauseState{
			Paused:       c.globalPaused,
			Reason:       c.globalPauseReason,
			PausedAt:     pausedAt,
			ActiveGlobal: c.activeGlobal,
			MaxGlobal:    c.maxGlobal,
		}
		return nil
	})
	return out
}

// Counts returns the current live active-bot counts for one thread and globally.
func (c *RuntimeController) Counts(projectID, threadID string) (threadActive, globalActive, maxGlobal int) {
	key := threadKey{projectID: strings.TrimSpace(projectID), threadID: strings.TrimSpace(threadID)}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		threadActive = c.activePerThread[key]
		globalActive = c.activeGlobal
		maxGlobal = c.maxGlobal
		return nil
	})
	return threadActive, globalActive, maxGlobal
}

// SetGlobalPaused updates global pause state. When pausing and cancelActive is
// true, all currently executing bot turns are immediately cancelled outside the mutex.
func (c *RuntimeController) SetGlobalPaused(paused bool, reason string, cancelActive bool, now time.Time) int {
	var cancels []context.CancelFunc
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		c.globalPaused = paused
		if paused {
			c.globalPauseReason = strings.TrimSpace(reason)
			t := now.UTC()
			c.globalPausedAt = &t
			if cancelActive {
				for _, r := range c.activeRuns {
					cancels = append(cancels, r.cancel)
				}
			}
		} else {
			c.globalPauseReason = ""
			c.globalPausedAt = nil
		}
		c.broadcastLocked()
		return nil
	})
	for _, fn := range cancels {
		fn()
	}
	return len(cancels)
}

// CancelThread immediately cancels all active bot turns belonging to (projectID, threadID).
func (c *RuntimeController) CancelThread(projectID, threadID string) int {
	key := threadKey{projectID: strings.TrimSpace(projectID), threadID: strings.TrimSpace(threadID)}
	var cancels []context.CancelFunc
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		for _, r := range c.activeRuns {
			if r.key == key {
				cancels = append(cancels, r.cancel)
			}
		}
		c.broadcastLocked()
		return nil
	})
	for _, fn := range cancels {
		fn()
	}
	return len(cancels)
}

// CancelConversation immediately cancels all active bot turns in conversationID.
func (c *RuntimeController) CancelConversation(conversationID string) int {
	cid := strings.TrimSpace(conversationID)
	var cancels []context.CancelFunc
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		for _, r := range c.activeRuns {
			if r.conversationID == cid {
				cancels = append(cancels, r.cancel)
			}
		}
		c.broadcastLocked()
		return nil
	})
	for _, fn := range cancels {
		fn()
	}
	return len(cancels)
}

// TryAcquireSlot attempts non-blocking reservation of one active-bot slot.
// Used by synchronous bot-to-bot hops (e.g. conduit_ask_bot) to guarantee
// deadlock-free bounded concurrency.
func (c *RuntimeController) TryAcquireSlot(
	parent context.Context,
	projectID, threadID, conversationID string,
	botID bots.BotID,
	maxPerThread int,
	threadPaused bool,
) (context.Context, func(), error) {
	runCtx, release, _, err := c.tryAcquireOrWaitCh(parent, projectID, threadID, conversationID, botID, maxPerThread, threadPaused)
	return runCtx, release, err
}

// tryAcquireOrWaitCh atomically checks pause & concurrency bounds, reserves a
// slot on success, OR captures the current notify channel under the SAME mutex
// critical section on concurrency saturation (eliminating lost-wakeup races).
func (c *RuntimeController) tryAcquireOrWaitCh(
	parent context.Context,
	projectID, threadID, conversationID string,
	botID bots.BotID,
	maxPerThread int,
	threadPaused bool,
) (context.Context, func(), chan struct{}, error) {
	if err := parent.Err(); err != nil {
		return nil, nil, nil, err
	}
	if maxPerThread <= 0 {
		maxPerThread = domain.DefaultMaxConcurrentThread
	}
	key := threadKey{projectID: strings.TrimSpace(projectID), threadID: strings.TrimSpace(threadID)}
	var runCtx context.Context
	var runID uint64
	var cancel context.CancelFunc
	var waitCh chan struct{}

	err := lockscope.WithMutexLock(&c.mu, func() error {
		if c.globalPaused {
			return fmt.Errorf("%w: global pause is active", domain.ErrPaused)
		}
		if threadPaused {
			return fmt.Errorf("%w: thread is paused", domain.ErrPaused)
		}
		if key.threadID != "" && c.activePerThread[key] >= maxPerThread {
			waitCh = c.notify
			return fmt.Errorf("%w: thread concurrency limit reached (%d/%d)", domain.ErrConcurrencyLimit, c.activePerThread[key], maxPerThread)
		}
		if c.activeGlobal >= c.maxGlobal {
			waitCh = c.notify
			return fmt.Errorf("%w: global concurrency limit reached (%d/%d)", domain.ErrConcurrencyLimit, c.activeGlobal, c.maxGlobal)
		}
		runCtx, cancel = context.WithCancel(parent)
		c.nextRunSeq++
		runID = c.nextRunSeq
		c.activeGlobal++
		if key.threadID != "" {
			c.activePerThread[key]++
		}
		c.activeRuns[runID] = &activeRun{
			key:            key,
			conversationID: strings.TrimSpace(conversationID),
			botID:          botID,
			cancel:         cancel,
		}
		c.wg.Add(1)
		return nil
	})
	if err != nil {
		return nil, nil, waitCh, err
	}

	var once sync.Once
	release := func() {
		once.Do(func() {
			cancel()
			_ = lockscope.WithMutexLock(&c.mu, func() error {
				if _, ok := c.activeRuns[runID]; ok {
					delete(c.activeRuns, runID)
					c.activeGlobal--
					if key.threadID != "" {
						c.activePerThread[key]--
						if c.activePerThread[key] <= 0 {
							delete(c.activePerThread, key)
						}
					}
					c.broadcastLocked()
				}
				return nil
			})
			c.wg.Done()
		})
	}
	return runCtx, release, nil, nil
}

// WaitAcquireSlot waits until a concurrency slot is available (or parent cancels
// or pause activates) and reserves it without lost-wakeup races. Used when
// fanning out a human message (e.g. @all or @group) across more bots than maxPerThread.
func (c *RuntimeController) WaitAcquireSlot(
	parent context.Context,
	projectID, threadID, conversationID string,
	botID bots.BotID,
	maxPerThread int,
	isThreadPaused func() bool,
) (context.Context, func(), error) {
	for {
		if err := parent.Err(); err != nil {
			return nil, nil, err
		}
		paused := false
		if isThreadPaused != nil {
			paused = isThreadPaused()
		}
		runCtx, release, waitCh, err := c.tryAcquireOrWaitCh(parent, projectID, threadID, conversationID, botID, maxPerThread, paused)
		if err == nil {
			return runCtx, release, nil
		}
		if !errors.Is(err, domain.ErrConcurrencyLimit) || waitCh == nil {
			return nil, nil, err
		}
		select {
		case <-parent.Done():
			return nil, nil, parent.Err()
		case <-waitCh:
		}
	}
}

// Shutdown cancels all active bot turns and waits bounded by ctx for them to exit.
func (c *RuntimeController) Shutdown(ctx context.Context) error {
	c.SetGlobalPaused(true, "daemon shutting down", true, time.Now().UTC())
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// broadcastLocked wakes all waiters waiting on a slot release or pause change.
// Must be called while c.mu is held.
func (c *RuntimeController) broadcastLocked() {
	close(c.notify)
	c.notify = make(chan struct{})
}
