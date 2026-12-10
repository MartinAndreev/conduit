// Package httpapi exposes the Conduit daemon's unified local HTTP + WebSocket
// API over Unix domain sockets and loopback TCP with per-instance authentication.
package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	DefaultTicketTTL        = 30 * time.Second
	DefaultMaxActiveTickets = 1024
)

var ErrTicketCapacityReached = errors.New("maximum pending websocket tickets reached")

type ticketEntry struct {
	expiresAt time.Time
	used      bool
}

// TicketStore issues and atomically consumes single-use short-lived WebSocket
// auth tickets for browser/WebView clients that cannot set Authorization headers.
type TicketStore struct {
	ttl    time.Duration
	maxCap int
	now    func() time.Time
	random io.Reader

	mu      sync.Mutex
	entries map[string]ticketEntry
}

func NewTicketStore(ttl time.Duration, maxCap int, now func() time.Time, random io.Reader) *TicketStore {
	if ttl <= 0 {
		ttl = DefaultTicketTTL
	}
	if maxCap <= 0 {
		maxCap = DefaultMaxActiveTickets
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if random == nil {
		random = rand.Reader
	}
	return &TicketStore{
		ttl:     ttl,
		maxCap:  maxCap,
		now:     now,
		random:  random,
		entries: make(map[string]ticketEntry),
	}
}

// Issue creates one new single-use ticket bounded by ttl and maxCap.
func (s *TicketStore) Issue() (string, time.Time, error) {
	var raw [24]byte
	if _, err := io.ReadFull(s.random, raw[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("generate websocket ticket: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	now := s.now()
	expiresAt := now.Add(s.ttl)

	err := lockscope.WithMutexLock(&s.mu, func() error {
		s.purgeExpiredLocked(now)
		if len(s.entries) >= s.maxCap {
			return ErrTicketCapacityReached
		}
		s.entries[token] = ticketEntry{expiresAt: expiresAt}
		return nil
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

// Consume evaluates the ticket auth rule and atomically marks a valid ticket used
// inside one mutex scope so concurrent upgrades cannot reuse the same ticket.
func (s *TicketStore) Consume(ticket string) rules.AuthDecision {
	now := s.now()
	var decision rules.AuthDecision
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		entry, found := s.entries[ticket]
		decision = rules.DecideTicketAuth(rules.TicketAuthFacts{
			TicketProvided: ticket != "",
			Found:          found,
			Used:           entry.used,
			Now:            now,
			ExpiresAt:      entry.expiresAt,
		})
		if decision.Kind == rules.AuthAllowed {
			entry.used = true
			s.entries[ticket] = entry
		}
		return nil
	})
	return decision
}

func (s *TicketStore) purgeExpiredLocked(now time.Time) {
	for key, entry := range s.entries {
		if now.After(entry.expiresAt) {
			delete(s.entries, key)
		}
	}
}
