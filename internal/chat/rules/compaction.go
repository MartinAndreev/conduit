package rules

import "fmt"

// CompactionDecisionKind classifies the outcome of DecideCompaction.
type CompactionDecisionKind string

const (
	// CompactApply indicates messages [FromSequence..ThroughSequence] should be
	// summarized into a new durable compaction checkpoint while keeping the
	// trailing recent messages verbatim.
	CompactApply CompactionDecisionKind = "apply"
	// CompactNoOp indicates there are too few uncompacted messages to compact.
	CompactNoOp CompactionDecisionKind = "noop"
	// CompactInvalidFacts indicates inconsistent sequence bounds.
	CompactInvalidFacts CompactionDecisionKind = "invalid_facts"
)

// CompactionFacts supplies explicit sequence counts for DecideCompaction.
type CompactionFacts struct {
	// LatestCompactedSequence is the highest message sequence already covered
	// by the latest compaction checkpoint (0 if none exists yet).
	LatestCompactedSequence int64
	// LatestMessageSequence is the highest message sequence currently stored.
	LatestMessageSequence int64
	// KeepRecent is how many most-recent messages stay verbatim after compaction.
	// Zero defaults to DefaultCompactionKeepRecent (or 2 for explicit /compact when short).
	KeepRecent int
	// Explicit reports whether a human explicitly invoked `/compact`.
	Explicit bool
	// MinUncompacted is the minimum uncompacted message count required for automatic compaction.
	MinUncompacted int
}

// CompactionDecision is the deterministic result of DecideCompaction.
type CompactionDecision struct {
	Kind            CompactionDecisionKind `json:"kind"`
	Reason          string                 `json:"reason"`
	FromSequence    int64                  `json:"from_sequence,omitempty"`
	ThroughSequence int64                  `json:"through_sequence,omitempty"`
	KeptCount       int64                  `json:"kept_count,omitempty"`
}

// DecideCompaction determines which sequence window of a conversation should be
// folded into a durable compaction checkpoint while retaining full history in Turso.
func DecideCompaction(f CompactionFacts) CompactionDecision {
	if f.LatestCompactedSequence < 0 || f.LatestMessageSequence < 0 || f.KeepRecent < 0 {
		return CompactionDecision{
			Kind:   CompactInvalidFacts,
			Reason: "sequence numbers and keep_recent must be non-negative",
		}
	}
	if f.LatestCompactedSequence > f.LatestMessageSequence {
		return CompactionDecision{
			Kind:   CompactInvalidFacts,
			Reason: fmt.Sprintf("latest_compacted_sequence (%d) exceeds latest_message_sequence (%d)", f.LatestCompactedSequence, f.LatestMessageSequence),
		}
	}

	uncompacted := f.LatestMessageSequence - f.LatestCompactedSequence
	if uncompacted == 0 {
		return CompactionDecision{
			Kind:   CompactNoOp,
			Reason: "no new messages since the last compaction checkpoint",
		}
	}

	keep := int64(f.KeepRecent)
	if keep == 0 {
		if f.Explicit && uncompacted <= int64(DefaultCompactionKeepRecent) {
			// When a user explicitly runs /compact on a shorter chat, keep at
			// least the last 2 messages verbatim if possible so compaction still helps.
			keep = 2
		} else {
			keep = DefaultCompactionKeepRecent
		}
	}

	if !f.Explicit {
		minUncompacted := int64(f.MinUncompacted)
		if minUncompacted <= 0 {
			minUncompacted = DefaultCompactionMinMessages
		}
		if uncompacted < minUncompacted {
			return CompactionDecision{
				Kind:      CompactNoOp,
				Reason:    fmt.Sprintf("only %d uncompacted message(s); automatic compaction threshold is %d", uncompacted, minUncompacted),
				KeptCount: uncompacted,
			}
		}
	}

	if uncompacted <= keep {
		return CompactionDecision{
			Kind:      CompactNoOp,
			Reason:    fmt.Sprintf("only %d uncompacted message(s); keeping up to %d recent message(s) verbatim leaves nothing to compact", uncompacted, keep),
			KeptCount: uncompacted,
		}
	}

	fromSeq := f.LatestCompactedSequence + 1
	throughSeq := f.LatestMessageSequence - keep
	return CompactionDecision{
		Kind:            CompactApply,
		Reason:          fmt.Sprintf("compacting messages %d..%d and keeping %d recent message(s) verbatim", fromSeq, throughSeq, keep),
		FromSequence:    fromSeq,
		ThroughSequence: throughSeq,
		KeptCount:       keep,
	}
}
