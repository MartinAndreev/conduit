// Package rules owns pure, deterministic business policy rules for Conduit
// multi-agent group chat, 2-mode Private DM (Thread Private DM + Global Bot
// Home Chat), bot-to-bot loop guards, attachment capability/size gating,
// slash-command resolution, and context compaction.
// It performs no I/O, acquires no locks, and imports no parent or infra packages.
package rules

import (
	"slices"
	"strings"
)

// Domain defaults and bounds shared with Turso schema v5 CHECK constraints.
const (
	DefaultMaxBotHops               = 6
	MaxConfiguredBotHops            = 50
	DefaultMaxConcurrentPerThread   = 2
	MaxConfiguredConcurrentThread   = 16
	DefaultMaxConcurrentGlobal      = 6
	MaxConfiguredConcurrentGlobal   = 64
	DefaultMaxImageBytes            = 10 * 1024 * 1024 // 10 MiB
	DefaultMaxFileBytes             = 5 * 1024 * 1024  // 5 MiB
	DefaultMaxTotalAttachmentBytes  = 20 * 1024 * 1024 // 20 MiB
	DefaultMaxInlineTextBytes       = 64 * 1024        // 64 KiB
	DefaultMaxAttachmentsPerMessage = 10
	DefaultCompactionKeepRecent     = 8
	DefaultCompactionMinMessages    = 12
	MaxMessageContentBytes          = 128 * 1024 // 128 KiB
	MaxSummaryBytes                 = 64 * 1024  // 64 KiB
)

// ConversationMode distinguishes the three chat conversation spaces in spec 016.
type ConversationMode string

const (
	// ModeGroup is the shared project-thread group chat visible to all active bots.
	ModeGroup ConversationMode = "group"
	// ModeThreadDM is a 1:1 Private DM sub-thread inside a project thread,
	// strictly isolated from all other bots in the thread.
	ModeThreadDM ConversationMode = "thread_dm"
	// ModeGlobalHome is a 1:1 Global Bot Home Chat outside any project context,
	// used for research, SOUL.md/SKILL.md updates, and global Bot Memory.
	ModeGlobalHome ConversationMode = "global_home"
)

// ConversationModes returns all supported conversation modes in canonical order.
func ConversationModes() []ConversationMode {
	return []ConversationMode{ModeGroup, ModeThreadDM, ModeGlobalHome}
}

// ValidConversationMode reports whether m is a supported conversation mode.
func ValidConversationMode(m ConversationMode) bool {
	return slices.Contains(ConversationModes(), m)
}

// IsPrivateDM reports whether m is one of the two 1:1 Private DM modes.
func (m ConversationMode) IsPrivateDM() bool {
	return m == ModeThreadDM || m == ModeGlobalHome
}

// DefaultAddressingMode controls who receives a human group-chat message that
// contains no explicit @mention.
type DefaultAddressingMode string

const (
	// DefaultAddressAll delivers untagged human messages to all active bots in the thread (spec 016 default).
	DefaultAddressAll DefaultAddressingMode = "all"
	// DefaultAddressExplicit requires an explicit @bot, @group, or @all mention to wake bots.
	DefaultAddressExplicit DefaultAddressingMode = "explicit_only"
	// DefaultAddressBot routes untagged human messages to a configured default bot.
	DefaultAddressBot DefaultAddressingMode = "default_bot"
)

// DefaultAddressingModes returns all supported default addressing modes.
func DefaultAddressingModes() []DefaultAddressingMode {
	return []DefaultAddressingMode{DefaultAddressAll, DefaultAddressExplicit, DefaultAddressBot}
}

// ValidDefaultAddressingMode reports whether m is a supported default addressing mode.
func ValidDefaultAddressingMode(m DefaultAddressingMode) bool {
	return slices.Contains(DefaultAddressingModes(), m)
}

// AuthorKind identifies who authored a chat message.
type AuthorKind string

const (
	AuthorHuman  AuthorKind = "human"
	AuthorBot    AuthorKind = "bot"
	AuthorSystem AuthorKind = "system"
)

// AuthorKinds returns all supported message author kinds.
func AuthorKinds() []AuthorKind {
	return []AuthorKind{AuthorHuman, AuthorBot, AuthorSystem}
}

// ValidAuthorKind reports whether k is a supported message author kind.
func ValidAuthorKind(k AuthorKind) bool {
	return slices.Contains(AuthorKinds(), k)
}

// AttachmentKind classifies a chat attachment for capability and delivery checks.
type AttachmentKind string

const (
	AttachmentImage AttachmentKind = "image"
	AttachmentText  AttachmentKind = "text"
	AttachmentFile  AttachmentKind = "file"
)

// AttachmentKinds returns all supported attachment kinds.
func AttachmentKinds() []AttachmentKind {
	return []AttachmentKind{AttachmentImage, AttachmentText, AttachmentFile}
}

// ValidAttachmentKind reports whether k is a supported attachment kind.
func ValidAttachmentKind(k AttachmentKind) bool {
	return slices.Contains(AttachmentKinds(), k)
}

// SlashCommandCategory distinguishes the sources populating the `/` palette.
type SlashCommandCategory string

const (
	SlashCategorySkill   SlashCommandCategory = "skill"
	SlashCategoryBuiltin SlashCommandCategory = "builtin"
	SlashCategoryMCP     SlashCommandCategory = "mcp"
)

// NormalizeSlashCommand normalizes a slash command token (leading '/', lowercase).
func NormalizeSlashCommand(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "/") {
		return "", false
	}
	name := strings.ToLower(strings.TrimPrefix(s, "/"))
	if len(name) == 0 || len(name) > 64 {
		return "", false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isLower && !isDigit {
				return "", false
			}
			continue
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return "", false
		}
	}
	return "/" + name, true
}
