package execution

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	domainexec "github.com/MartinAndreev/conduit/internal/execution"
	"github.com/MartinAndreev/conduit/internal/execution/dispatch"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// DefaultWarmSessionIdleTTL controls how long an idle warm harness session
// stays alive in the pool before being closed to reclaim memory and processes.
const DefaultWarmSessionIdleTTL = 10 * time.Minute

// SessionPoolKey uniquely identifies a reusable warm harness session for one
// bot in one conversation, workspace, and model/sandbox configuration.
type SessionPoolKey struct {
	ConversationID      string
	ProjectID           string
	ThreadID            string
	BotID               string
	WorkspaceDir        string
	HarnessID           string
	ProviderID          string
	ModelID             string
	Variant             string
	SpeedMode           string
	ContextWindowTokens int64
	ReadOnly            bool
	ScopeKind           string
	DeniedCapsKey       string
}

// PooledSession holds one warm provider.Session, its single live EventStream
// (eventstream.Broker is single-subscriber), its MCP session lease, and its
// monotonic assignment revision across turns.
type PooledSession struct {
	Key          SessionPoolKey
	Session      provider.Session
	Stream       provider.EventStream
	SessionID    sessions.ID
	Assignment   provider.AssignmentRef
	Capabilities provider.CapabilitySnapshot
	MCPLease     *appmcp.LeaseHandle
	ActiveTurnID   provider.AdapterTurnID
	Busy           bool
	CloseOnRelease bool
	LastUsedAt     time.Time
	CloseFunc      func()
}

// SessionPool maintains warm per-(conversation, bot) harness sessions for
// zero-cold-start multi-turn reuse and mid-turn Steer dispatch. All synchronous
// state transitions use lockscope.WithMutexLock; session I/O and CloseFunc calls
// run strictly outside the mutex.
type SessionPool struct {
	mu      sync.Mutex
	entries map[SessionPoolKey]*PooledSession
	idleTTL time.Duration
	now     func() time.Time
	newID   func(prefix string) (string, error)
}

// NewSessionPool creates a SessionPool with the given idle TTL (defaults to
// DefaultWarmSessionIdleTTL when <= 0).
func NewSessionPool(idleTTL time.Duration) *SessionPool {
	if idleTTL <= 0 {
		idleTTL = DefaultWarmSessionIdleTTL
	}
	return &SessionPool{
		entries: make(map[SessionPoolKey]*PooledSession),
		idleTTL: idleTTL,
		now:     func() time.Time { return time.Now().UTC() },
		newID:   id.New,
	}
}

func (p *SessionPool) currentTime() time.Time {
	if p.now != nil {
		return p.now().UTC()
	}
	return time.Now().UTC()
}

func (p *SessionPool) nextID(prefix string) (string, error) {
	if p.newID != nil {
		return p.newID(prefix)
	}
	return id.New(prefix)
}

// HasIdle reports whether an unexpired idle warm session currently exists for key.
func (p *SessionPool) HasIdle(key SessionPoolKey) bool {
	if p == nil {
		return false
	}
	now := p.currentTime()
	var ok bool
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		entry, exists := p.entries[key]
		if exists && !entry.Busy && now.Sub(entry.LastUsedAt) <= p.idleTTL {
			ok = true
		}
		return nil
	})
	return ok
}

// CheckoutIdle reserves an existing idle warm session for key. The assignment
// keeps its revision: a new turn runs on the session's stored revision, which
// only an advanced Steer moves (see TrySteerActive). Expired idle sessions are
// evicted and closed outside the mutex.
func (p *SessionPool) CheckoutIdle(key SessionPoolKey) (*PooledSession, bool) {
	if p == nil {
		return nil, false
	}
	now := p.currentTime()
	var checkedOut *PooledSession
	var toClose []func()

	_ = lockscope.WithMutexLock(&p.mu, func() error {
		// Opportunistically sweep any expired idle entries.
		for k, e := range p.entries {
			if !e.Busy && now.Sub(e.LastUsedAt) > p.idleTTL {
				delete(p.entries, k)
				if e.CloseFunc != nil {
					toClose = append(toClose, e.CloseFunc)
				}
			}
		}
		entry, exists := p.entries[key]
		if !exists || entry.Busy {
			return nil
		}
		entry.Busy = true
		entry.ActiveTurnID = ""
		entry.LastUsedAt = now
		checkedOut = entry
		return nil
	})

	for _, fn := range toClose {
		fn()
	}
	return checkedOut, checkedOut != nil
}

// RegisterActive registers a freshly opened session into the pool as Busy. Any
// prior idle/stale entry under the same key is replaced and closed outside the
// lock; a prior Busy entry is NEVER disrupted (its turn keeps running undisturbed).
func (p *SessionPool) RegisterActive(entry *PooledSession) {
	if p == nil || entry == nil {
		return
	}
	now := p.currentTime()
	var replacedClose func()
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		if prev, exists := p.entries[entry.Key]; exists && prev != entry {
			if prev.Busy {
				// Never kill an active turn on the same pool key; this entry will
				// close itself on Release once its own turn finishes.
				entry.Busy = true
				entry.CloseOnRelease = true
				entry.LastUsedAt = now
				return nil
			}
			replacedClose = prev.CloseFunc
		}
		entry.Busy = true
		entry.LastUsedAt = now
		p.entries[entry.Key] = entry
		return nil
	})
	if replacedClose != nil {
		replacedClose()
	}
}

// SetActiveTurn records the adapter turn ID of a currently executing pooled turn
// so concurrent follow-ups can steer it mid-flight.
func (p *SessionPool) SetActiveTurn(key SessionPoolKey, entry *PooledSession, turnID provider.AdapterTurnID) {
	if p == nil || entry == nil {
		return
	}
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		if cur, exists := p.entries[key]; exists && cur == entry {
			cur.ActiveTurnID = turnID
		}
		return nil
	})
}

// Release transitions entry back to idle when reusable is true and entry is
// still owned by the pool; otherwise it removes entry and closes it outside the lock.
func (p *SessionPool) Release(entry *PooledSession, reusable bool) {
	if entry == nil {
		return
	}
	if p == nil {
		if entry.CloseFunc != nil {
			entry.CloseFunc()
		}
		return
	}
	now := p.currentTime()
	var closeFn func()
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		cur, exists := p.entries[entry.Key]
		if reusable && !entry.CloseOnRelease && exists && cur == entry && !cur.CloseOnRelease {
			cur.Busy = false
			cur.ActiveTurnID = ""
			cur.LastUsedAt = now
			return nil
		}
		if exists && cur == entry {
			delete(p.entries, entry.Key)
		}
		closeFn = entry.CloseFunc
		return nil
	})
	if closeFn != nil {
		closeFn()
	}
}

// TrySteerActive attempts to dispatch a mid-turn Steer into a currently active,
// steerable pooled session matching conversationID and botID. Returns
// (result, true, err) if a steerable session was found and Steer was attempted,
// or (zero, false, nil) if no active steerable session exists.
func (p *SessionPool) TrySteerActive(
	ctx context.Context,
	service Service,
	conversationID, botID string,
	parts []provider.InputPart,
) (DispatchResult, bool, error) {
	if p == nil || len(parts) == 0 {
		return DispatchResult{}, false, nil
	}
	cid := strings.TrimSpace(conversationID)
	bid := strings.TrimSpace(botID)
	if cid == "" || bid == "" {
		return DispatchResult{}, false, nil
	}

	var (
		target     *PooledSession
		session    provider.Session
		sessionID  sessions.ID
		curAssign  provider.AssignmentRef
		nextAssign provider.AssignmentRef
		turnID     provider.AdapterTurnID
	)

	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for _, entry := range p.entries {
			if entry.Key.ConversationID != cid || entry.Key.BotID != bid {
				continue
			}
			if !entry.Busy || entry.ActiveTurnID == "" || entry.Session == nil {
				continue
			}
			if entry.Capabilities.SupportFor(provider.CapabilitySteerActiveTurn) != provider.SupportSupported {
				continue
			}
			target = entry
			session = entry.Session
			sessionID = entry.SessionID
			curAssign = entry.Assignment
			nextAssign = entry.Assignment
			nextAssign.Revision++
			turnID = entry.ActiveTurnID
			break
		}
		return nil
	})

	if target == nil {
		return DispatchResult{}, false, nil
	}
	intentRaw, err := p.nextID("steer")
	if err != nil {
		return DispatchResult{}, true, err
	}
	res, err := service.Steer(ctx, session, SteerRequest{
		IntentID:  domainexec.IntentID(intentRaw),
		SessionID: sessionID,
		Session:   session.Ref(),
		Current:   curAssign,
		New:       nextAssign,
		ExpectedTurn: provider.TurnRef{
			AdapterTurnID: turnID,
		},
		Mode:   provider.DeliverActiveTurn,
		Parts:  parts,
		Memory: MemoryOptions{Mode: MemoryModeNone},
	})
	p.settleSteer(target, nextAssign, res, err)
	return res, true, err
}

// settleSteer keeps the pooled assignment equal to the session's stored one
// after a Steer: it moves to next only when the store advanced. When delivery
// or its record is uncertain the revisions may differ, so the session is not
// reused after its current turn.
func (p *SessionPool) settleSteer(entry *PooledSession, next provider.AssignmentRef, res DispatchResult, err error) {
	var settlement *dispatch.SettlementError
	uncertain := errors.As(err, &settlement) || res.Kind == ResultDeliveryUnknown ||
		res.Dispatch.Outcome.Outcome == domainexec.OutcomeUnknown
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		switch {
		case uncertain:
			entry.CloseOnRelease = true
		case err == nil && res.Dispatch.Outcome.Advanced:
			entry.Assignment = next
		}
		return nil
	})
}

// EvictConversation removes and closes idle warm sessions belonging to
// conversationID, and marks any currently Busy session CloseOnRelease so active
// turns are never killed mid-flight (e.g. by background auto-compaction).
func (p *SessionPool) EvictConversation(conversationID string) int {
	if p == nil {
		return 0
	}
	cid := strings.TrimSpace(conversationID)
	var toClose []func()
	marked := 0
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k, e := range p.entries {
			if k.ConversationID == cid {
				if e.Busy {
					e.CloseOnRelease = true
					marked++
					continue
				}
				delete(p.entries, k)
				if e.CloseFunc != nil {
					toClose = append(toClose, e.CloseFunc)
				}
			}
		}
		return nil
	})
	for _, fn := range toClose {
		fn()
	}
	return len(toClose) + marked
}

// EvictConversationBot removes and closes idle warm sessions belonging strictly
// to (conversationID, botID), marking Busy ones CloseOnRelease.
func (p *SessionPool) EvictConversationBot(conversationID, botID string) int {
	if p == nil {
		return 0
	}
	cid := strings.TrimSpace(conversationID)
	bid := strings.TrimSpace(botID)
	if cid == "" || bid == "" {
		return 0
	}
	var toClose []func()
	marked := 0
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k, e := range p.entries {
			if k.ConversationID == cid && k.BotID == bid {
				if e.Busy {
					e.CloseOnRelease = true
					marked++
					continue
				}
				delete(p.entries, k)
				if e.CloseFunc != nil {
					toClose = append(toClose, e.CloseFunc)
				}
			}
		}
		return nil
	})
	for _, fn := range toClose {
		fn()
	}
	return len(toClose) + marked
}

// HasConversationBot reports whether at least one warm session exists in the
// pool for (conversationID, botID).
func (p *SessionPool) HasConversationBot(conversationID, botID string) bool {
	if p == nil {
		return false
	}
	cid := strings.TrimSpace(conversationID)
	bid := strings.TrimSpace(botID)
	if cid == "" || bid == "" {
		return false
	}
	found := false
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k := range p.entries {
			if k.ConversationID == cid && k.BotID == bid {
				found = true
				return nil
			}
		}
		return nil
	})
	return found
}

// EvictThread removes and closes all warm sessions belonging to (projectID, threadID).
func (p *SessionPool) EvictThread(projectID, threadID string) int {
	if p == nil {
		return 0
	}
	pid := strings.TrimSpace(projectID)
	tid := strings.TrimSpace(threadID)
	var toClose []func()
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k, e := range p.entries {
			if k.ProjectID == pid && k.ThreadID == tid {
				delete(p.entries, k)
				if e.CloseFunc != nil {
					toClose = append(toClose, e.CloseFunc)
				}
			}
		}
		return nil
	})
	for _, fn := range toClose {
		fn()
	}
	return len(toClose)
}

// CloseAll evicts and closes every warm session in the pool (used on daemon shutdown
// and global pause/stop).
func (p *SessionPool) CloseAll() int {
	if p == nil {
		return 0
	}
	var toClose []func()
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k, e := range p.entries {
			delete(p.entries, k)
			if e.CloseFunc != nil {
				toClose = append(toClose, e.CloseFunc)
			}
		}
		return nil
	})
	for _, fn := range toClose {
		fn()
	}
	return len(toClose)
}

// PooledSessionInfo is a read-only summary of one active or warm harness
// session in the pool for Resource Monitor observability.
type PooledSessionInfo struct {
	Key        SessionPoolKey
	SessionID  sessions.ID
	Busy       bool
	LastUsedAt time.Time
}

// Snapshot returns read-only metadata for all pooled sessions currently held.
func (p *SessionPool) Snapshot() []PooledSessionInfo {
	if p == nil {
		return nil
	}
	var out []PooledSessionInfo
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		out = make([]PooledSessionInfo, 0, len(p.entries))
		for _, e := range p.entries {
			out = append(out, PooledSessionInfo{
				Key:        e.Key,
				SessionID:  e.SessionID,
				Busy:       e.Busy,
				LastUsedAt: e.LastUsedAt,
			})
		}
		return nil
	})
	return out
}

// EvictSession forcefully removes and closes any pooled session matching
// conversationID and botID (closing outside the lock). Returns evicted count.
func (p *SessionPool) EvictSession(conversationID, botID string) int {
	if p == nil {
		return 0
	}
	cid := strings.TrimSpace(conversationID)
	bid := strings.TrimSpace(botID)
	var toClose []func()
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k, e := range p.entries {
			if (cid == "" || k.ConversationID == cid) && (bid == "" || k.BotID == bid) {
				delete(p.entries, k)
				if e.CloseFunc != nil {
					toClose = append(toClose, e.CloseFunc)
				}
			}
		}
		return nil
	})
	for _, fn := range toClose {
		fn()
	}
	return len(toClose)
}

// EvictByWorkspaceDir closes any pooled warm session whose WorkspaceDir is
// equal to or nested inside dirPath (used before removing a worktree on disk).
func (p *SessionPool) EvictByWorkspaceDir(dirPath string) int {
	if p == nil {
		return 0
	}
	target := strings.TrimRight(strings.TrimSpace(dirPath), "/\\")
	if target == "" {
		return 0
	}
	var toClose []func()
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		for k, e := range p.entries {
			ws := strings.TrimRight(strings.TrimSpace(k.WorkspaceDir), "/\\")
			if ws == target || strings.HasPrefix(ws, target+"/") || strings.HasPrefix(ws, target+"\\") {
				delete(p.entries, k)
				if e.CloseFunc != nil {
					toClose = append(toClose, e.CloseFunc)
				}
			}
		}
		return nil
	})
	for _, fn := range toClose {
		fn()
	}
	return len(toClose)
}

// Size returns the current number of pooled warm sessions.
func (p *SessionPool) Size() int {
	if p == nil {
		return 0
	}
	var n int
	_ = lockscope.WithMutexLock(&p.mu, func() error {
		n = len(p.entries)
		return nil
	})
	return n
}
