package rules

type CursorReplayKind string

const (
	ReplayStartLive      CursorReplayKind = "start_live"
	ReplayFromBuffer     CursorReplayKind = "replay_from_buffer"
	ReplayResyncRequired CursorReplayKind = "resync_required"
)

type CursorReplayFacts struct {
	CurrentInstanceID   string
	RequestedInstanceID string
	AfterCursor         uint64
	HeadCursor          uint64
	OldestCursor        uint64
	HasBufferedEvents   bool
}

type CursorReplayDecision struct {
	Kind       CursorReplayKind
	ReasonCode string
	Reason     string
}

// DecideCursorReplay determines how a WebSocket subscription should initialize
// given the client's last observed cursor and the daemon's retained window.
func DecideCursorReplay(f CursorReplayFacts) CursorReplayDecision {
	if f.RequestedInstanceID != "" && f.RequestedInstanceID != f.CurrentInstanceID {
		return CursorReplayDecision{
			Kind:       ReplayResyncRequired,
			ReasonCode: "instance_changed",
			Reason:     "daemon instance changed since client last connected; client must resync snapshots",
		}
	}
	if f.AfterCursor == 0 {
		return CursorReplayDecision{
			Kind:   ReplayStartLive,
			Reason: "no prior cursor supplied; streaming live events from head",
		}
	}
	if f.AfterCursor == f.HeadCursor {
		return CursorReplayDecision{
			Kind:   ReplayStartLive,
			Reason: "client cursor already matches current head",
		}
	}
	if f.AfterCursor > f.HeadCursor {
		return CursorReplayDecision{
			Kind:       ReplayResyncRequired,
			ReasonCode: "cursor_ahead_of_head",
			Reason:     "requested cursor is ahead of daemon head; client must resync snapshots",
		}
	}
	if !f.HasBufferedEvents || f.OldestCursor == 0 {
		return CursorReplayDecision{
			Kind:       ReplayResyncRequired,
			ReasonCode: "cursor_expired",
			Reason:     "daemon retains no events covering the requested cursor; client must resync snapshots",
		}
	}
	if f.AfterCursor < f.OldestCursor-1 {
		return CursorReplayDecision{
			Kind:       ReplayResyncRequired,
			ReasonCode: "cursor_expired",
			Reason:     "requested cursor predates the retained ring buffer window; client must resync snapshots",
		}
	}
	return CursorReplayDecision{
		Kind:   ReplayFromBuffer,
		Reason: "all missed events are available in the retained buffer",
	}
}
