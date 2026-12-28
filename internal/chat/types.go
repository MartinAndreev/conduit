// Package chat owns Conduit's multi-agent group chat, 2-mode Private DM
// (Thread Private DM + Global Bot Home Chat), loop-guard state, attachment
// metadata, slash-command catalog, durable context compaction models,
// deterministic history rendering with DM isolation invariants, and
// consumer-side persistence ports. It performs no I/O.
package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/chat/rules"
)

// Domain bounds shared with Turso schema v5 CHECK constraints.
const (
	MaxIdentityBytes           = 256
	MaxMessageContentBytes     = rules.MaxMessageContentBytes
	MaxSummaryBytes            = rules.MaxSummaryBytes
	DefaultMaxBotHops          = rules.DefaultMaxBotHops
	DefaultMaxConcurrentThread = rules.DefaultMaxConcurrentPerThread
	DefaultMaxConcurrentGlobal = rules.DefaultMaxConcurrentGlobal
	DefaultMaxImageBytes       = rules.DefaultMaxImageBytes
	DefaultMaxFileBytes        = rules.DefaultMaxFileBytes
	DefaultMaxTotalAttachBytes = rules.DefaultMaxTotalAttachmentBytes
	DefaultMaxInlineTextBytes  = rules.DefaultMaxInlineTextBytes
)

// Type aliases re-exported from internal/chat/rules (owner -> rules).
type (
	ConversationMode           = rules.ConversationMode
	DefaultAddressingMode      = rules.DefaultAddressingMode
	AuthorKind                 = rules.AuthorKind
	AttachmentKind             = rules.AttachmentKind
	SlashCommandCategory       = rules.SlashCommandCategory
	SlashCommandItem           = rules.SlashCommandItem
	RoutingDecisionKind        = rules.RoutingDecisionKind
	MessageRoutingDecision     = rules.MessageRoutingDecision
	HopTriggerKind             = rules.HopTriggerKind
	BotHopDecisionKind         = rules.BotHopDecisionKind
	BotHopDecision             = rules.BotHopDecision
	AttachmentDeliveryKind     = rules.AttachmentDeliveryKind
	AttachmentPlanMode         = rules.AttachmentPlanMode
	AttachmentDeliveryDecision = rules.AttachmentDeliveryDecision
	SlashDecisionKind          = rules.SlashDecisionKind
	SlashCommandDecision       = rules.SlashCommandDecision
	CompactionDecisionKind     = rules.CompactionDecisionKind
	CompactionDecision         = rules.CompactionDecision
)

const (
	ModeGroup      = rules.ModeGroup
	ModeThreadDM   = rules.ModeThreadDM
	ModeGlobalHome = rules.ModeGlobalHome

	DefaultAddressAll      = rules.DefaultAddressAll
	DefaultAddressExplicit = rules.DefaultAddressExplicit
	DefaultAddressBot      = rules.DefaultAddressBot

	AuthorHuman  = rules.AuthorHuman
	AuthorBot    = rules.AuthorBot
	AuthorSystem = rules.AuthorSystem

	AttachmentImage = rules.AttachmentImage
	AttachmentText  = rules.AttachmentText
	AttachmentFile  = rules.AttachmentFile

	SlashCategorySkill   = rules.SlashCategorySkill
	SlashCategoryBuiltin = rules.SlashCategoryBuiltin
	SlashCategoryMCP     = rules.SlashCategoryMCP

	HopTriggerMCPAskBot = rules.HopTriggerMCPAskBot
	HopTriggerMention   = rules.HopTriggerMention
)

var (
	ErrInvalidRequest     = errors.New("chat: invalid request")
	ErrNotFound           = errors.New("chat: not found")
	ErrIsolationViolation = errors.New("chat: private DM isolation violation")
	ErrPaused             = errors.New("chat: conversation or daemon is paused")
	ErrHopLimitReached    = errors.New("chat: bot-to-bot hop limit reached; thread auto-paused")
	ErrConcurrencyLimit   = errors.New("chat: active bot concurrency limit reached")
	ErrAttachmentTooLarge = errors.New("chat: attachment exceeds maximum allowed size")
	ErrUnsupportedImage   = errors.New("chat: target harness does not support image attachments")
	ErrUnsupportedFile    = errors.New("chat: target harness does not support non-inlinable file attachments")
	ErrUnknownSlash       = errors.New("chat: unknown slash command")
	ErrUnknownTarget      = errors.New("chat: unknown mention target")
)

// ContentHash computes the canonical "sha256:<64 lowercase hex>" digest.
func ContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Conversation identifies one isolated chat timeline:
//   - group:       (project_id, thread_id, mode="group", dm_bot_id="")
//   - thread_dm:   (project_id, thread_id, mode="thread_dm", dm_bot_id=<bot>)
//   - global_home: (project_id="", thread_id="", mode="global_home", dm_bot_id=<bot>)
type Conversation struct {
	ID        string           `json:"id"`
	Mode      ConversationMode `json:"mode"`
	ProjectID string           `json:"project_id,omitempty"`
	ThreadID  string           `json:"thread_id,omitempty"`
	DMBotID   bots.BotID       `json:"dm_bot_id,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
}

// CollapsibleEntry holds one internal reasoning block or MCP tool call
// attached to a bot message; rendered collapsed by default in clients.
type CollapsibleEntry struct {
	Kind       string `json:"kind"` // "reasoning" | "mcp_tool_call" | "tool_activity"
	Label      string `json:"label"`
	Detail     string `json:"detail,omitempty"`
	Status     string `json:"status,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Collapsed  bool   `json:"collapsed"`
}

// Message is one durable, redacted turn or system notice inside a Conversation.
type Message struct {
	ID                     string             `json:"id"`
	ConversationID         string             `json:"conversation_id"`
	Sequence               int64              `json:"sequence"`
	AuthorKind             AuthorKind         `json:"author_kind"`
	AuthorID               string             `json:"author_id"`
	Content                string             `json:"content"`
	Mentions               []string           `json:"mentions,omitempty"`
	TargetBots             []bots.BotID       `json:"target_bots,omitempty"`
	SlashCommand           string             `json:"slash_command,omitempty"`
	HopDepth               int                `json:"hop_depth,omitempty"`
	SessionID              string             `json:"session_id,omitempty"`
	RunID                  string             `json:"run_id,omitempty"`
	Collapsible            []CollapsibleEntry `json:"collapsible,omitempty"`
	Attachments            []Attachment       `json:"attachments,omitempty"`
	RedactionPolicyVersion string             `json:"redaction_policy_version"`
	CreatedAt              time.Time          `json:"created_at"`
}

// Attachment records one bounded, locally stored file or image attached to a conversation/message.
type Attachment struct {
	ID             string         `json:"id"`
	ConversationID string         `json:"conversation_id"`
	MessageID      string         `json:"message_id,omitempty"`
	FileName       string         `json:"file_name"`
	MediaType      string         `json:"media_type"`
	Kind           AttachmentKind `json:"kind"`
	SizeBytes      int64          `json:"size_bytes"`
	ContentHash    string         `json:"content_hash"`
	StorageURI     string         `json:"storage_uri"`
	CreatedAt      time.Time      `json:"created_at"`
}

// CompactionCheckpoint records one durable `/compact` summary window for a
// conversation while all underlying Message rows remain intact in storage.
type CompactionCheckpoint struct {
	ID                     string    `json:"id"`
	ConversationID         string    `json:"conversation_id"`
	FromSequence           int64     `json:"from_sequence"`
	ThroughSequence        int64     `json:"through_sequence"`
	Summary                string    `json:"summary"`
	Strategy               string    `json:"strategy"` // "bot_summary" | "extractive"
	SummaryBotID           string    `json:"summary_bot_id,omitempty"`
	RedactionPolicyVersion string    `json:"redaction_policy_version"`
	CreatedAt              time.Time `json:"created_at"`
}

// ThreadSettings holds durable per-thread chat routing, loop-guard, concurrency,
// and pause state for one project thread.
type ThreadSettings struct {
	ProjectID              string                `json:"project_id"`
	ThreadID               string                `json:"thread_id"`
	DefaultAddressing      DefaultAddressingMode `json:"default_addressing"`
	DefaultBotID           bots.BotID            `json:"default_bot_id,omitempty"`
	ActiveBots             []bots.BotID          `json:"active_bots,omitempty"`
	MaxBotHops             int                   `json:"max_bot_hops"`
	MaxConcurrentBots      int                   `json:"max_concurrent_bots"`
	ConsecutiveBotHops     int                   `json:"consecutive_bot_hops"`
	Paused                 bool                  `json:"paused"`
	PauseReason            string                `json:"pause_reason,omitempty"`
	PausedAt               *time.Time            `json:"paused_at,omitempty"`
	Version                int64                 `json:"version"`
	UpdatedAt              time.Time             `json:"updated_at"`
}

// GroupChatDefaults is the global choice of who answers a group message without
// an @mention in chats that have no choice of their own.
type GroupChatDefaults struct {
	DefaultAddressing DefaultAddressingMode `json:"default_addressing"`
	DefaultBotID      bots.BotID            `json:"default_bot_id,omitempty"`
}

// DefaultThreadSettings returns the defaults for a project thread. A zero
// defaults value means all, the spec-016 default.
func DefaultThreadSettings(projectID, threadID string, activeBots []bots.BotID, defaults GroupChatDefaults) ThreadSettings {
	if defaults.DefaultAddressing == "" {
		defaults.DefaultAddressing = DefaultAddressAll
	}
	return ThreadSettings{
		ProjectID:         projectID,
		ThreadID:          threadID,
		DefaultAddressing: defaults.DefaultAddressing,
		DefaultBotID:      defaults.DefaultBotID,
		ActiveBots:        activeBots,
		MaxBotHops:        DefaultMaxBotHops,
		MaxConcurrentBots: DefaultMaxConcurrentThread,
	}
}
