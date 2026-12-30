package chat

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/memory/render"
)

// RenderHistoryRequest provides all inputs to render conversation history for
// a specific recipient bot turn.
type RenderHistoryRequest struct {
	Conversation   Conversation
	RecipientBotID bots.BotID
	Compaction     *CompactionCheckpoint
	Messages       []Message
	Marker         render.Marker
	// ExcludeMessageID optionally skips a message already passed as the primary
	// user instruction part to avoid duplication.
	ExcludeMessageID string
	// ActiveParticipants optionally lists the active bot participants in a group
	// conversation (e.g. "@kyle (Kyle, reviewer)") so bots know who else is in
	// the room.
	ActiveParticipants []string
	// HandoffPreface optionally carries a one-shot structured briefing compiled
	// when the user switched harness/model/effort in this direct conversation.
	HandoffPreface string
}

// RenderedHistory is the bounded, boundary-marked conversation history block
// injected into a bot's turn context.
type RenderedHistory struct {
	Text             string
	IncludedMessages int
	HasCompaction    bool
	CompactedThrough int64
	EstimatedTokens  int64
}

// RenderConversationContext builds a deterministic, marker-delimited history
// block for RecipientBotID while strictly enforcing 2-mode Private DM isolation:
//   - For ModeThreadDM / ModeGlobalHome, RecipientBotID MUST equal Conversation.DMBotID.
//     Any mismatch fails closed with ErrIsolationViolation.
//   - Every supplied message MUST belong strictly to Conversation.ID (and if a
//     CompactionCheckpoint is provided, it MUST also belong to Conversation.ID).
//   - When Compaction is present, messages with Sequence <= Compaction.ThroughSequence
//     are omitted because they are represented by the compaction summary.
func RenderConversationContext(req RenderHistoryRequest) (RenderedHistory, error) {
	if strings.TrimSpace(req.Conversation.ID) == "" {
		return RenderedHistory{}, fmt.Errorf("%w: conversation id is required", ErrInvalidRequest)
	}
	if req.RecipientBotID == "" {
		return RenderedHistory{}, fmt.Errorf("%w: recipient bot id is required", ErrInvalidRequest)
	}
	if req.Conversation.Mode.IsPrivateDM() && req.RecipientBotID != req.Conversation.DMBotID {
		return RenderedHistory{}, fmt.Errorf("%w: %s conversation belongs exclusively to @%s, refused for @%s",
			ErrIsolationViolation, req.Conversation.Mode, req.Conversation.DMBotID, req.RecipientBotID)
	}
	if req.Compaction != nil && req.Compaction.ConversationID != req.Conversation.ID {
		return RenderedHistory{}, fmt.Errorf("%w: compaction checkpoint belongs to conversation %q, not %q",
			ErrIsolationViolation, req.Compaction.ConversationID, req.Conversation.ID)
	}
	for _, m := range req.Messages {
		if m.ConversationID != req.Conversation.ID {
			return RenderedHistory{}, fmt.Errorf("%w: message %q belongs to conversation %q, not %q",
				ErrIsolationViolation, m.ID, m.ConversationID, req.Conversation.ID)
		}
	}

	openTag := "<<<CONDUIT_CHAT_HISTORY>>>"
	closeTag := "<<<END_CONDUIT_CHAT_HISTORY>>>"
	markerToken := string(req.Marker)
	if markerToken != "" {
		openTag = fmt.Sprintf("<<<CONDUIT_CHAT_HISTORY:%s>>>", markerToken)
		closeTag = fmt.Sprintf("<<<END_CONDUIT_CHAT_HISTORY:%s>>>", markerToken)
	}
	sanitize := func(s string) string {
		if markerToken != "" {
			s = strings.ReplaceAll(s, markerToken, "[neutralized-marker]")
		}
		s = strings.ReplaceAll(s, "<<<CONDUIT_CHAT_HISTORY", "[neutralized-tag")
		s = strings.ReplaceAll(s, "<<<END_CONDUIT_CHAT_HISTORY", "[neutralized-end-tag")
		return s
	}

	var compactedThrough int64
	hasCompaction := false
	if req.Compaction != nil && strings.TrimSpace(req.Compaction.Summary) != "" {
		hasCompaction = true
		compactedThrough = req.Compaction.ThroughSequence
	}

	filtered := make([]Message, 0, len(req.Messages))
	for _, m := range req.Messages {
		if m.Sequence <= compactedThrough {
			continue
		}
		if req.ExcludeMessageID != "" && m.ID == req.ExcludeMessageID {
			continue
		}
		filtered = append(filtered, m)
	}

	handoffPreface := strings.TrimSpace(req.HandoffPreface)
	if !hasCompaction && len(filtered) == 0 && len(req.ActiveParticipants) == 0 && handoffPreface == "" {
		return RenderedHistory{}, nil
	}

	var b strings.Builder
	b.WriteString(openTag)
	b.WriteString("\n")
	switch req.Conversation.Mode {
	case ModeGroup:
		fmt.Fprintf(&b, "Conversation: Thread Group Chat (project=%s, thread=%s)\n", sanitize(req.Conversation.ProjectID), sanitize(req.Conversation.ThreadID))
		if len(req.ActiveParticipants) > 0 {
			clean := make([]string, 0, len(req.ActiveParticipants))
			for _, p := range req.ActiveParticipants {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					clean = append(clean, sanitize(trimmed))
				}
			}
			if len(clean) > 0 {
				fmt.Fprintf(&b, "Active bot participants in this chat: %s\n", strings.Join(clean, ", "))
				b.WriteString("Mention rule: writing a plain @handle at a word boundary outside code spans and blockquotes immediately wakes that bot and spends a hop. Only use plain @handle when handing off an action to run right now, and do not also @mention a bot you just called via conduit_ask_bot. When citing a teammate, describing future steps, or waiting on the human, write their name without @, bolded (**@name**), or in backticks (`@name`).\n")
			}
		}
	case ModeThreadDM:
		fmt.Fprintf(&b, "Conversation: Thread Private DM with @%s (project=%s, thread=%s — strictly private, not shared with other bots)\n",
			req.Conversation.DMBotID, sanitize(req.Conversation.ProjectID), sanitize(req.Conversation.ThreadID))
	case ModeGlobalHome:
		fmt.Fprintf(&b, "Conversation: Global Bot Home Chat with @%s (outside any project context)\n", req.Conversation.DMBotID)
	}

	if handoffPreface != "" {
		b.WriteString("\n## Model Handoff Briefing\n")
		b.WriteString(sanitize(handoffPreface))
		b.WriteString("\n")
	}

	if hasCompaction {
		fmt.Fprintf(&b, "\n## Compacted Summary (messages 1..%d)\n", compactedThrough)
		b.WriteString(sanitize(strings.TrimSpace(req.Compaction.Summary)))
		b.WriteString("\n")
	}

	if len(filtered) > 0 {
		b.WriteString("\n## Recent Messages\n")
		for _, m := range filtered {
			authorLabel := formatAuthorLabel(m.AuthorKind, m.AuthorID)
			fmt.Fprintf(&b, "[#%d %s]: %s\n", m.Sequence, sanitize(authorLabel), indentHeaders(sanitize(strings.TrimSpace(m.Content))))
			for _, att := range m.Attachments {
				fmt.Fprintf(&b, "  - attachment: %s (%s, %d bytes)\n", sanitize(att.FileName), sanitize(att.MediaType), att.SizeBytes)
			}
		}
	}

	b.WriteString("\n")
	b.WriteString(closeTag)
	text := b.String()
	return RenderedHistory{
		Text:             text,
		IncludedMessages: len(filtered),
		HasCompaction:    hasCompaction,
		CompactedThrough: compactedThrough,
		EstimatedTokens:  int64((len(text) + 3) / 4),
	}, nil
}

// TruncateUTF8Bytes truncates s to at most maxBytes without splitting a multi-byte UTF-8 rune.
func TruncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// BuildExtractiveCompactionSummary builds a deterministic, UTF-8-safe, bounded
// summary from a previous compaction checkpoint (if any) plus the messages
// being compacted. Used when `/compact` runs without an LLM summarizer or as fallback.
func BuildExtractiveCompactionSummary(previous *CompactionCheckpoint, msgs []Message, maxBytes int) string {
	if maxBytes <= 0 || maxBytes > MaxSummaryBytes {
		maxBytes = MaxSummaryBytes
	}
	var b strings.Builder
	if previous != nil && strings.TrimSpace(previous.Summary) != "" {
		const header = "Previous checkpoint summary:\n"
		const sep = "\n\n"
		prevBudget := maxBytes / 2
		if prevBudget < 256 {
			prevBudget = maxBytes
		}
		prevText := strings.TrimSpace(previous.Summary)
		if len(header)+len(prevText)+len(sep) > prevBudget {
			avail := prevBudget - len(header) - len(sep) - 3
			if avail > 0 {
				prevText = TruncateUTF8Bytes(prevText, avail) + "..."
			} else {
				prevText = ""
			}
		}
		if prevText != "" && b.Len()+len(header)+len(prevText)+len(sep) <= maxBytes {
			b.WriteString(header)
			b.WriteString(prevText)
			b.WriteString(sep)
		}
	}
	const highlightsHeader = "Compacted highlights:\n"
	if b.Len()+len(highlightsHeader) <= maxBytes {
		b.WriteString(highlightsHeader)
	}
	for _, m := range msgs {
		line := strings.ReplaceAll(strings.TrimSpace(m.Content), "\n", " ")
		if len(line) > 240 {
			line = TruncateUTF8Bytes(line, 237) + "..."
		}
		entry := fmt.Sprintf("- #%d %s: %s\n", m.Sequence, formatAuthorLabel(m.AuthorKind, m.AuthorID), line)
		if b.Len()+len(entry) > maxBytes {
			const tail = "... (truncated to summary bound)\n"
			if b.Len()+len(tail) <= maxBytes {
				b.WriteString(tail)
			}
			break
		}
		b.WriteString(entry)
	}
	return strings.TrimSpace(TruncateUTF8Bytes(b.String(), maxBytes))
}

func formatAuthorLabel(kind AuthorKind, id string) string {
	id = strings.TrimSpace(id)
	switch kind {
	case AuthorBot:
		if strings.HasPrefix(id, "@") {
			return id
		}
		if id == "" {
			return "@bot"
		}
		return "@" + id
	case AuthorHuman:
		if id == "" {
			return "human"
		}
		return id
	default:
		if id == "" {
			return "system"
		}
		if pluginID, ok := PluginOfAuthor(id); ok {
			return "plugin " + pluginID
		}
		return "system:" + id
	}
}

var headerRe = regexp.MustCompile(`(^|[\n\r\v\f\x{85}\x{2028}\x{2029}])([ \t]*\[#\d)`)

// indentHeaders keeps a line in a message from looking like the start of another
// message, for example one from a human.
func indentHeaders(content string) string {
	return headerRe.ReplaceAllString(content, "$1  \\$2")
}
