package pminfra

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// ErrRateLimited signals that a PM provider's local rate-limit guard or remote
// 429 backoff prevented dispatching a request.
var ErrRateLimited = errors.New("pm provider rate limit exceeded")

// RateLimitError carries structured retry and quota metadata when ErrRateLimited triggers.
type RateLimitError struct {
	Provider   string
	RetryAfter time.Duration
	ResetAt    time.Time
	Remaining  int
	Message    string
}

func (e *RateLimitError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", ErrRateLimited.Error(), e.Message)
	}
	return fmt.Sprintf("%s (%s): retry after %s", ErrRateLimited.Error(), e.Provider, e.RetryAfter.Round(time.Second))
}

func (e *RateLimitError) Unwrap() error {
	return ErrRateLimited
}

// RateLimitSnapshot aliases the domain plugins.RateLimitSnapshot contract.
type RateLimitSnapshot = plugins.RateLimitSnapshot

// RateLimitInspector aliases the domain plugins.RateLimitInspector contract.
type RateLimitInspector = plugins.RateLimitInspector

// RateLimiterConfig bounds outbound HTTP calls for a single PM provider.
type RateLimiterConfig struct {
	Provider    string
	WindowLimit int
	Window      time.Duration
	DailyLimit  int
	Now         func() time.Time
}

// RateLimiter enforces sliding-window, daily-budget, and remote 429 / Retry-After
// cooldown protection so Kanban/Story polling never exhausts provider quotas
// (for example, ClickUp's 100 requests/day free-tier ceiling).
type RateLimiter struct {
	provider    string
	windowLimit int
	window      time.Duration
	dailyLimit  int
	now         func() time.Time

	mu            sync.Mutex
	windowCalls   []time.Time
	dayKey        string
	dailyUsed     int
	cooldownUntil time.Time
	remoteLeft    *int
}

// NewRateLimiter creates a configured RateLimiter with safe defaults.
func NewRateLimiter(cfg RateLimiterConfig) *RateLimiter {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	win := cfg.Window
	if win <= 0 {
		win = time.Minute
	}
	winLimit := cfg.WindowLimit
	if winLimit <= 0 {
		winLimit = 60
	}
	return &RateLimiter{
		provider:    cfg.Provider,
		windowLimit: winLimit,
		window:      win,
		dailyLimit:  cfg.DailyLimit,
		now:         nowFn,
	}
}

// Acquire reserves one outbound request slot or returns a *RateLimitError.
func (r *RateLimiter) Acquire() error {
	if r == nil {
		return nil
	}
	now := r.now().UTC()
	var rateErr error
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		if now.Before(r.cooldownUntil) {
			wait := r.cooldownUntil.Sub(now)
			rateErr = &RateLimitError{
				Provider:   r.provider,
				RetryAfter: wait,
				ResetAt:    r.cooldownUntil,
				Remaining:  0,
				Message:    fmt.Sprintf("%s rate-limited; retry in %s", r.provider, wait.Round(time.Second)),
			}
			return nil
		}

		// Prune expired sliding window timestamps.
		cutoff := now.Add(-r.window)
		kept := r.windowCalls[:0]
		for _, ts := range r.windowCalls {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		r.windowCalls = kept

		if r.windowLimit > 0 && len(r.windowCalls) >= r.windowLimit {
			oldest := r.windowCalls[0]
			resetAt := oldest.Add(r.window)
			wait := resetAt.Sub(now)
			if wait < time.Second {
				wait = time.Second
			}
			rateErr = &RateLimitError{
				Provider:   r.provider,
				RetryAfter: wait,
				ResetAt:    resetAt,
				Remaining:  0,
				Message:    fmt.Sprintf("%s window budget (%d/%s) reached", r.provider, r.windowLimit, r.window),
			}
			return nil
		}

		dayKey := now.Format("2006-01-02")
		if r.dayKey != dayKey {
			r.dayKey = dayKey
			r.dailyUsed = 0
		}
		if r.dailyLimit > 0 && r.dailyUsed >= r.dailyLimit {
			tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
			rateErr = &RateLimitError{
				Provider:   r.provider,
				RetryAfter: tomorrow.Sub(now),
				ResetAt:    tomorrow,
				Remaining:  0,
				Message:    fmt.Sprintf("%s daily safety budget (%d/day) reached", r.provider, r.dailyLimit),
			}
			return nil
		}

		r.windowCalls = append(r.windowCalls, now)
		r.dailyUsed++
		return nil
	})
	return rateErr
}

// ObserveResponse inspects remote HTTP status and standard rate-limit headers
// to apply protective cooldowns on 429 or exhausted remote quota.
func (r *RateLimiter) ObserveResponse(statusCode int, headers http.Header) {
	if r == nil {
		return
	}
	now := r.now().UTC()
	var parsedLeft *int
	if raw := firstHeader(headers, "X-RateLimit-Remaining", "X-Ratelimit-Remaining"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			parsedLeft = &n
		}
	}

	var cooldown time.Time
	if retryRaw := firstHeader(headers, "Retry-After"); retryRaw != "" {
		if secs, err := strconv.Atoi(retryRaw); err == nil && secs > 0 {
			cooldown = now.Add(time.Duration(secs) * time.Second)
		} else if parsedTime, err := http.ParseTime(retryRaw); err == nil && parsedTime.After(now) {
			cooldown = parsedTime.UTC()
		}
	}
	if cooldown.IsZero() {
		if resetRaw := firstHeader(headers, "X-RateLimit-Reset", "X-Ratelimit-Reset"); resetRaw != "" {
			if epoch, err := strconv.ParseInt(resetRaw, 10, 64); err == nil && epoch > 0 {
				var resetTime time.Time
				if epoch > 1_000_000_000_000 { // milliseconds
					resetTime = time.UnixMilli(epoch).UTC()
				} else {
					resetTime = time.Unix(epoch, 0).UTC()
				}
				if statusCode == http.StatusTooManyRequests || (parsedLeft != nil && *parsedLeft == 0) {
					if resetTime.After(now) {
						cooldown = resetTime
					}
				}
			}
		}
	}
	if statusCode == http.StatusTooManyRequests && cooldown.IsZero() {
		cooldown = now.Add(30 * time.Second)
	}

	_ = lockscope.WithMutexLock(&r.mu, func() error {
		if parsedLeft != nil {
			v := *parsedLeft
			r.remoteLeft = &v
		}
		if cooldown.After(r.cooldownUntil) {
			r.cooldownUntil = cooldown
		}
		return nil
	})
}

// Snapshot returns the current rate-limit usage and cooldown status.
func (r *RateLimiter) Snapshot() RateLimitSnapshot {
	if r == nil {
		return RateLimitSnapshot{}
	}
	now := r.now().UTC()
	var snap RateLimitSnapshot
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		cutoff := now.Add(-r.window)
		used := 0
		for _, ts := range r.windowCalls {
			if ts.After(cutoff) {
				used++
			}
		}
		dailyUsed := r.dailyUsed
		if r.dayKey != now.Format("2006-01-02") {
			dailyUsed = 0
		}
		snap = RateLimitSnapshot{
			Provider:    r.provider,
			WindowLimit: r.windowLimit,
			WindowUsed:  used,
			DailyLimit:  r.dailyLimit,
			DailyUsed:   dailyUsed,
		}
		if r.remoteLeft != nil {
			v := *r.remoteLeft
			snap.RemoteLeft = &v
		}
		if now.Before(r.cooldownUntil) {
			t := r.cooldownUntil
			snap.CooldownUntil = &t
		}
		return nil
	})
	return snap
}

func firstHeader(h http.Header, keys ...string) string {
	if h == nil {
		return ""
	}
	for _, k := range keys {
		if v := strings.TrimSpace(h.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

// ttlCache stores short-lived read responses (e.g. 20-30s) so frequent Kanban
// refreshes do not burn external API quotas. Write operations call InvalidateAll.
type ttlCache[T any] struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]cacheEntry[T]
}

type cacheEntry[T any] struct {
	value     T
	expiresAt time.Time
}

func newTTLCache[T any](ttl time.Duration, nowFn func() time.Time) *ttlCache[T] {
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	if ttl <= 0 {
		ttl = 20 * time.Second
	}
	return &ttlCache[T]{
		ttl:     ttl,
		now:     nowFn,
		entries: make(map[string]cacheEntry[T]),
	}
}

func (c *ttlCache[T]) Get(key string) (T, bool) {
	var zero T
	if c == nil {
		return zero, false
	}
	now := c.now().UTC()
	var found bool
	var val T
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		ent, ok := c.entries[key]
		if !ok || !now.Before(ent.expiresAt) {
			delete(c.entries, key)
			return nil
		}
		val = ent.value
		found = true
		return nil
	})
	return val, found
}

func (c *ttlCache[T]) Set(key string, val T) {
	if c == nil {
		return
	}
	now := c.now().UTC()
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if len(c.entries) >= 64 {
			for k, ent := range c.entries {
				if !now.Before(ent.expiresAt) {
					delete(c.entries, k)
				}
			}
		}
		c.entries[key] = cacheEntry[T]{
			value:     val,
			expiresAt: now.Add(c.ttl),
		}
		return nil
	})
}

func (c *ttlCache[T]) InvalidateAll() {
	if c == nil {
		return
	}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		clear(c.entries)
		return nil
	})
}


