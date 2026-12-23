package chat

import (
	"context"

	"github.com/MartinAndreev/conduit/internal/bots"
)

// ConversationLookup identifies a unique conversation by mode and scope keys.
type ConversationLookup struct {
	Mode      ConversationMode
	ProjectID string
	ThreadID  string
	DMBotID   bots.BotID
}

// Store is the consumer-side durable persistence port for chat conversations,
// messages, attachments, compaction checkpoints, and per-thread chat settings.
// Implemented by internal/storage/turso.
type Store interface {
	GetConversation(ctx context.Context, id string) (Conversation, bool, error)
	FindConversation(ctx context.Context, lookup ConversationLookup) (Conversation, bool, error)
	CreateConversation(ctx context.Context, conv Conversation) (Conversation, error)
	ListThreadConversations(ctx context.Context, projectID, threadID string) ([]Conversation, error)
	ListGlobalHomeConversations(ctx context.Context) ([]Conversation, error)

	AppendMessage(ctx context.Context, msg Message, attachmentIDs []string) (Message, error)
	ListMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]Message, error)
	ListMessagesBefore(ctx context.Context, conversationID string, beforeSeq int64, limit int) ([]Message, error)
	ListRecentMessages(ctx context.Context, conversationID string, limit int) ([]Message, error)
	LatestMessageSequence(ctx context.Context, conversationID string) (int64, error)

	CreateAttachment(ctx context.Context, att Attachment) (Attachment, error)
	GetAttachment(ctx context.Context, id string) (Attachment, bool, error)
	ListAttachmentsByIDs(ctx context.Context, conversationID string, ids []string) ([]Attachment, error)

	AppendCompaction(ctx context.Context, cp CompactionCheckpoint) (CompactionCheckpoint, error)
	LatestCompaction(ctx context.Context, conversationID string) (CompactionCheckpoint, bool, error)
	ListCompactions(ctx context.Context, conversationID string, limit int) ([]CompactionCheckpoint, error)

	GetThreadSettings(ctx context.Context, projectID, threadID string) (ThreadSettings, bool, error)
	UpsertThreadSettings(ctx context.Context, settings ThreadSettings) (ThreadSettings, error)
}

// StoredBlob describes one attachment payload written to local blob storage.
type StoredBlob struct {
	StorageURI  string
	SizeBytes   int64
	ContentHash string
}

// AttachmentBlobStore safely stores and reads bounded local attachment payloads
// (e.g. under ~/.conduit/attachments/) with symlink-escape protection.
// Implemented by internal/chatinfra.
type AttachmentBlobStore interface {
	Save(ctx context.Context, attachmentID, fileName string, data []byte) (StoredBlob, error)
	Read(ctx context.Context, storageURI string, maxBytes int64) ([]byte, error)
	Delete(ctx context.Context, storageURI string) error
}
