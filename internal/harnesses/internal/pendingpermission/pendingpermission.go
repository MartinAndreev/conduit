// Package pendingpermission keeps the native permission requests that an
// adapter forwarded and that still wait for a human answer.
package pendingpermission

import (
	"fmt"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// Set maps permission IDs to the adapter's own data for answering them. The
// zero value is ready to use.
type Set[T any] struct {
	mu      sync.Mutex
	seq     uint64
	waiting map[provider.PermissionID]T
}

// Add keeps request and returns its ID. The native ID is used when it is free;
// one native object may ask twice, and the second request must not replace the
// first one.
func (s *Set[T]) Add(nativeID string, request T) provider.PermissionID {
	id := provider.PermissionID(nativeID)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.waiting == nil {
			s.waiting = make(map[provider.PermissionID]T)
		}
		s.seq++
		if _, taken := s.waiting[id]; taken || id == "" {
			id = provider.PermissionID(fmt.Sprintf("permission-%d", s.seq))
		}
		s.waiting[id] = request
		return nil
	})
	return id
}

// Take removes the request, so it is answered at most once.
func (s *Set[T]) Take(id provider.PermissionID) (T, bool) {
	var request T
	var found bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		request, found = s.waiting[id]
		delete(s.waiting, id)
		return nil
	})
	return request, found
}

// Waits reports whether the request still has no answer.
func (s *Set[T]) Waits(id provider.PermissionID) bool {
	var found bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		_, found = s.waiting[id]
		return nil
	})
	return found
}

// TakeWhere removes every request that match accepts and returns their IDs.
func (s *Set[T]) TakeWhere(match func(T) bool) []provider.PermissionID {
	var taken []provider.PermissionID
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for id, request := range s.waiting {
			if match(request) {
				taken = append(taken, id)
				delete(s.waiting, id)
			}
		}
		return nil
	})
	return taken
}
