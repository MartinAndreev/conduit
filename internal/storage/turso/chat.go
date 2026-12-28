package turso

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/model"
	"github.com/MartinAndreev/conduit/internal/storage/turso/internal/generated/table"
	jet "github.com/go-jet/jet/v2/sqlite"
)

// Chat returns the durable group chat, 2-mode Private DM, attachment,
// compaction, and thread settings persistence port (CON-6).
func (s *Store) Chat() chat.Store { return chatStore{db: s.db} }

var _ chat.Store = chatStore{}

type chatStore struct{ db *sql.DB }

func conversationScopeKeys(mode chat.ConversationMode, projectID, threadID string, dmBotID bots.BotID) (projKey, threadKey, botKey string, projPtr, threadPtr, botPtr *string) {
	p := strings.TrimSpace(projectID)
	th := strings.TrimSpace(threadID)
	b := strings.TrimSpace(string(dmBotID))
	switch mode {
	case chat.ModeGroup:
		return p, th, "", &p, &th, nil
	case chat.ModeThreadDM:
		return p, th, b, &p, &th, &b
	case chat.ModeGlobalHome:
		return "", "", b, nil, nil, &b
	default:
		return p, th, b, optionalStringPtr(p), optionalStringPtr(th), optionalStringPtr(b)
	}
}

func (s chatStore) GetConversation(ctx context.Context, id string) (chat.Conversation, bool, error) {
	t := table.ChatConversations
	stmt := jet.SELECT(
		t.ID, t.Mode, t.ProjectID, t.ThreadID, t.DmBotID, t.CreatedAt, t.UpdatedAt,
	).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
	query, args := stmt.Sql()
	conv, err := scanConversation(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Conversation{}, false, nil
	}
	if err != nil {
		return chat.Conversation{}, false, fmt.Errorf("get chat conversation: %w", err)
	}
	return conv, true, nil
}

func (s chatStore) FindConversation(ctx context.Context, lookup chat.ConversationLookup) (chat.Conversation, bool, error) {
	projKey, threadKey, botKey, _, _, _ := conversationScopeKeys(lookup.Mode, lookup.ProjectID, lookup.ThreadID, lookup.DMBotID)
	t := table.ChatConversations
	stmt := jet.SELECT(
		t.ID, t.Mode, t.ProjectID, t.ThreadID, t.DmBotID, t.CreatedAt, t.UpdatedAt,
	).FROM(t).WHERE(
		t.Mode.EQ(jet.String(string(lookup.Mode))).
			AND(t.ScopeProjectKey.EQ(jet.String(projKey))).
			AND(t.ScopeThreadKey.EQ(jet.String(threadKey))).
			AND(t.ScopeBotKey.EQ(jet.String(botKey))),
	)
	query, args := stmt.Sql()
	conv, err := scanConversation(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Conversation{}, false, nil
	}
	if err != nil {
		return chat.Conversation{}, false, fmt.Errorf("find chat conversation: %w", err)
	}
	return conv, true, nil
}

func (s chatStore) CreateConversation(ctx context.Context, conv chat.Conversation) (chat.Conversation, error) {
	conv.CreatedAt = conv.CreatedAt.UTC()
	conv.UpdatedAt = conv.UpdatedAt.UTC()
	projKey, threadKey, botKey, projPtr, threadPtr, botPtr := conversationScopeKeys(conv.Mode, conv.ProjectID, conv.ThreadID, conv.DMBotID)
	var result chat.Conversation
	err := withImmediateWrite(ctx, s.db, "create chat conversation", func(conn *sql.Conn) error {
		t := table.ChatConversations
		// Idempotent lookup under write lock so concurrent get-or-create converges cleanly.
		findStmt := jet.SELECT(
			t.ID, t.Mode, t.ProjectID, t.ThreadID, t.DmBotID, t.CreatedAt, t.UpdatedAt,
		).FROM(t).WHERE(
			t.Mode.EQ(jet.String(string(conv.Mode))).
				AND(t.ScopeProjectKey.EQ(jet.String(projKey))).
				AND(t.ScopeThreadKey.EQ(jet.String(threadKey))).
				AND(t.ScopeBotKey.EQ(jet.String(botKey))),
		)
		fq, fa := findStmt.Sql()
		existing, ferr := scanConversation(conn.QueryRowContext(ctx, fq, fa...))
		if ferr == nil {
			result = existing
			return nil
		}
		if !errors.Is(ferr, sql.ErrNoRows) {
			return fmt.Errorf("lookup existing conversation: %w", ferr)
		}

		row := model.ChatConversations{
			ID:              conv.ID,
			Mode:            string(conv.Mode),
			ScopeProjectKey: projKey,
			ScopeThreadKey:  threadKey,
			ScopeBotKey:     botKey,
			ProjectID:       projPtr,
			ThreadID:        threadPtr,
			DmBotID:         botPtr,
			CreatedAt:       formatStoredTime(conv.CreatedAt),
			UpdatedAt:       formatStoredTime(conv.UpdatedAt),
		}
		stmt := t.INSERT(t.AllColumns).MODEL(row)
		if err := execStatement(ctx, conn, "insert chat conversation", stmt); err != nil {
			return err
		}
		result = conv
		return nil
	})
	if err != nil {
		return chat.Conversation{}, err
	}
	return result, nil
}

func (s chatStore) ListThreadConversations(ctx context.Context, projectID, threadID string) ([]chat.Conversation, error) {
	t := table.ChatConversations
	stmt := jet.SELECT(
		t.ID, t.Mode, t.ProjectID, t.ThreadID, t.DmBotID, t.CreatedAt, t.UpdatedAt,
	).FROM(t).WHERE(
		t.ProjectID.EQ(jet.String(strings.TrimSpace(projectID))).
			AND(t.ThreadID.EQ(jet.String(strings.TrimSpace(threadID)))),
	).ORDER_BY(t.Mode.ASC(), t.DmBotID.ASC())
	query, args := stmt.Sql()
	return queryConversations(ctx, s.db, query, args)
}

func (s chatStore) ListGlobalHomeConversations(ctx context.Context) ([]chat.Conversation, error) {
	t := table.ChatConversations
	stmt := jet.SELECT(
		t.ID, t.Mode, t.ProjectID, t.ThreadID, t.DmBotID, t.CreatedAt, t.UpdatedAt,
	).FROM(t).WHERE(
		t.Mode.EQ(jet.String(string(chat.ModeGlobalHome))),
	).ORDER_BY(t.UpdatedAt.DESC(), t.DmBotID.ASC())
	query, args := stmt.Sql()
	return queryConversations(ctx, s.db, query, args)
}

func queryConversations(ctx context.Context, db *sql.DB, query string, args []any) ([]chat.Conversation, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list chat conversations: %w", err)
	}
	defer rows.Close()
	var out []chat.Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat conversations: %w", err)
	}
	return out, nil
}

func (s chatStore) AppendMessage(ctx context.Context, msg chat.Message, attachmentIDs []string) (chat.Message, error) {
	msg.CreatedAt = msg.CreatedAt.UTC()
	mentionsJSON, err := marshalOptionalJSON(msg.Mentions)
	if err != nil {
		return chat.Message{}, fmt.Errorf("marshal mentions: %w", err)
	}
	targetsJSON, err := marshalOptionalJSON(msg.TargetBots)
	if err != nil {
		return chat.Message{}, fmt.Errorf("marshal target bots: %w", err)
	}
	collapsibleJSON, err := marshalOptionalJSON(msg.Collapsible)
	if err != nil {
		return chat.Message{}, fmt.Errorf("marshal collapsible entries: %w", err)
	}

	var saved chat.Message
	err = withImmediateWrite(ctx, s.db, "append chat message", func(conn *sql.Conn) error {
		var maxSeq sql.NullInt64
		if err := conn.QueryRowContext(ctx, "SELECT MAX(sequence) FROM chat_messages WHERE conversation_id = ?", msg.ConversationID).Scan(&maxSeq); err != nil {
			return fmt.Errorf("read max message sequence: %w", err)
		}
		nextSeq := int64(1)
		if maxSeq.Valid {
			nextSeq = maxSeq.Int64 + 1
		}
		msg.Sequence = nextSeq

		t := table.ChatMessages
		row := model.ChatMessages{
			ID:                     msg.ID,
			ConversationID:         msg.ConversationID,
			Sequence:               msg.Sequence,
			AuthorKind:             string(msg.AuthorKind),
			AuthorID:               msg.AuthorID,
			Content:                msg.Content,
			MentionsJSON:           mentionsJSON,
			TargetBotsJSON:         targetsJSON,
			SlashCommand:           optionalStringPtr(msg.SlashCommand),
			HopDepth:               int64(msg.HopDepth),
			SessionID:              optionalStringPtr(msg.SessionID),
			RunID:                  optionalStringPtr(msg.RunID),
			CollapsibleJSON:        collapsibleJSON,
			RedactionPolicyVersion: msg.RedactionPolicyVersion,
			CreatedAt:              formatStoredTime(msg.CreatedAt),
		}
		if err := execStatement(ctx, conn, "insert chat message", t.INSERT(t.AllColumns).MODEL(row)); err != nil {
			return err
		}

		// Bind any pre-uploaded, unbound attachments belonging strictly to this conversation.
		if len(attachmentIDs) > 0 {
			attTable := table.ChatAttachments
			for _, attID := range attachmentIDs {
				upd := attTable.UPDATE(attTable.MessageID).SET(jet.String(msg.ID)).WHERE(
					attTable.ID.EQ(jet.String(attID)).
						AND(attTable.ConversationID.EQ(jet.String(msg.ConversationID))).
						AND(attTable.MessageID.IS_NULL()),
				)
				if err := execStatement(ctx, conn, "bind message attachment", upd); err != nil {
					return err
				}
			}
		}

		convTable := table.ChatConversations
		updConv := convTable.UPDATE(convTable.UpdatedAt).SET(jet.String(formatStoredTime(msg.CreatedAt))).WHERE(
			convTable.ID.EQ(jet.String(msg.ConversationID)),
		)
		if err := execStatement(ctx, conn, "touch conversation updated_at", updConv); err != nil {
			return err
		}

		saved = msg
		return nil
	})
	if err != nil {
		return chat.Message{}, err
	}
	if len(attachmentIDs) > 0 {
		atts, aerr := s.ListAttachmentsByIDs(ctx, msg.ConversationID, attachmentIDs)
		if aerr == nil {
			saved.Attachments = atts
		}
	}
	return saved, nil
}

func (s chatStore) ListMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]chat.Message, error) {
	if limit <= 0 {
		limit = 200
	}
	t := table.ChatMessages
	cond := t.ConversationID.EQ(jet.String(strings.TrimSpace(conversationID)))
	if afterSeq > 0 {
		cond = cond.AND(t.Sequence.GT(jet.Int(afterSeq)))
	}
	stmt := jet.SELECT(
		t.ID, t.ConversationID, t.Sequence, t.AuthorKind, t.AuthorID, t.Content,
		t.MentionsJSON, t.TargetBotsJSON, t.SlashCommand, t.HopDepth,
		t.SessionID, t.RunID, t.CollapsibleJSON, t.RedactionPolicyVersion, t.CreatedAt,
	).FROM(t).WHERE(cond).ORDER_BY(t.Sequence.ASC()).LIMIT(int64(limit))

	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	defer rows.Close()

	var msgs []chat.Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat messages: %w", err)
	}
	if len(msgs) == 0 {
		return nil, nil
	}

	return s.hydrateMessageAttachments(ctx, msgs)
}

func (s chatStore) ListMessagesBefore(ctx context.Context, conversationID string, beforeSeq int64, limit int) ([]chat.Message, error) {
	if limit <= 0 {
		limit = 200
	}
	t := table.ChatMessages
	cond := t.ConversationID.EQ(jet.String(strings.TrimSpace(conversationID)))
	if beforeSeq > 0 {
		cond = cond.AND(t.Sequence.LT(jet.Int(beforeSeq)))
	}
	stmt := jet.SELECT(
		t.ID, t.ConversationID, t.Sequence, t.AuthorKind, t.AuthorID, t.Content,
		t.MentionsJSON, t.TargetBotsJSON, t.SlashCommand, t.HopDepth,
		t.SessionID, t.RunID, t.CollapsibleJSON, t.RedactionPolicyVersion, t.CreatedAt,
	).FROM(t).WHERE(cond).ORDER_BY(t.Sequence.DESC()).LIMIT(int64(limit))

	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list chat messages before seq: %w", err)
	}
	defer rows.Close()

	var msgs []chat.Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat messages before seq: %w", err)
	}
	if len(msgs) == 0 {
		return nil, nil
	}
	// Reverse DESC rows back into canonical ascending sequence order.
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return s.hydrateMessageAttachments(ctx, msgs)
}

func (s chatStore) ListRecentMessages(ctx context.Context, conversationID string, limit int) ([]chat.Message, error) {
	return s.ListMessagesBefore(ctx, conversationID, 0, limit)
}

func (s chatStore) hydrateMessageAttachments(ctx context.Context, msgs []chat.Message) ([]chat.Message, error) {
	if len(msgs) == 0 {
		return nil, nil
	}
	msgIDs := make([]jet.Expression, 0, len(msgs))
	for _, m := range msgs {
		msgIDs = append(msgIDs, jet.String(m.ID))
	}
	attTable := table.ChatAttachments
	attStmt := jet.SELECT(
		attTable.ID, attTable.ConversationID, attTable.MessageID, attTable.FileName,
		attTable.MediaType, attTable.Kind, attTable.SizeBytes, attTable.ContentHash,
		attTable.StorageURI, attTable.CreatedAt,
	).FROM(attTable).WHERE(attTable.MessageID.IN(msgIDs...)).ORDER_BY(attTable.CreatedAt.ASC())
	aq, aa := attStmt.Sql()
	attRows, err := s.db.QueryContext(ctx, aq, aa...)
	if err != nil {
		return nil, fmt.Errorf("load message attachments: %w", err)
	}
	defer attRows.Close()
	byMsg := make(map[string][]chat.Attachment)
	for attRows.Next() {
		att, err := scanAttachment(attRows)
		if err != nil {
			return nil, err
		}
		byMsg[att.MessageID] = append(byMsg[att.MessageID], att)
	}
	if err := attRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate message attachments: %w", err)
	}
	for i := range msgs {
		if list, ok := byMsg[msgs[i].ID]; ok {
			msgs[i].Attachments = list
		}
	}
	return msgs, nil
}

func (s chatStore) LatestMessageSequence(ctx context.Context, conversationID string) (int64, error) {
	var maxSeq sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT MAX(sequence) FROM chat_messages WHERE conversation_id = ?", strings.TrimSpace(conversationID)).Scan(&maxSeq); err != nil {
		return 0, fmt.Errorf("read latest message sequence: %w", err)
	}
	if !maxSeq.Valid {
		return 0, nil
	}
	return maxSeq.Int64, nil
}

func (s chatStore) CreateAttachment(ctx context.Context, att chat.Attachment) (chat.Attachment, error) {
	att.CreatedAt = att.CreatedAt.UTC()
	err := withImmediateWrite(ctx, s.db, "create chat attachment", func(conn *sql.Conn) error {
		t := table.ChatAttachments
		row := model.ChatAttachments{
			ID:             att.ID,
			ConversationID: att.ConversationID,
			MessageID:      optionalStringPtr(att.MessageID),
			FileName:       att.FileName,
			MediaType:      att.MediaType,
			Kind:           string(att.Kind),
			SizeBytes:      att.SizeBytes,
			ContentHash:    att.ContentHash,
			StorageURI:     att.StorageURI,
			CreatedAt:      formatStoredTime(att.CreatedAt),
		}
		return execStatement(ctx, conn, "insert chat attachment", t.INSERT(t.AllColumns).MODEL(row))
	})
	if err != nil {
		return chat.Attachment{}, err
	}
	return att, nil
}

func (s chatStore) GetAttachment(ctx context.Context, id string) (chat.Attachment, bool, error) {
	t := table.ChatAttachments
	stmt := jet.SELECT(
		t.ID, t.ConversationID, t.MessageID, t.FileName, t.MediaType,
		t.Kind, t.SizeBytes, t.ContentHash, t.StorageURI, t.CreatedAt,
	).FROM(t).WHERE(t.ID.EQ(jet.String(strings.TrimSpace(id))))
	query, args := stmt.Sql()
	att, err := scanAttachment(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Attachment{}, false, nil
	}
	if err != nil {
		return chat.Attachment{}, false, fmt.Errorf("get chat attachment: %w", err)
	}
	return att, true, nil
}

func (s chatStore) ListAttachmentsByIDs(ctx context.Context, conversationID string, ids []string) ([]chat.Attachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	exprs := make([]jet.Expression, 0, len(ids))
	for _, id := range ids {
		exprs = append(exprs, jet.String(strings.TrimSpace(id)))
	}
	t := table.ChatAttachments
	stmt := jet.SELECT(
		t.ID, t.ConversationID, t.MessageID, t.FileName, t.MediaType,
		t.Kind, t.SizeBytes, t.ContentHash, t.StorageURI, t.CreatedAt,
	).FROM(t).WHERE(
		t.ConversationID.EQ(jet.String(strings.TrimSpace(conversationID))).
			AND(t.ID.IN(exprs...)),
	).ORDER_BY(t.CreatedAt.ASC())
	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list chat attachments by ids: %w", err)
	}
	defer rows.Close()
	var out []chat.Attachment
	for rows.Next() {
		att, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, att)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat attachments: %w", err)
	}
	return out, nil
}

func (s chatStore) AppendCompaction(ctx context.Context, cp chat.CompactionCheckpoint) (chat.CompactionCheckpoint, error) {
	cp.CreatedAt = cp.CreatedAt.UTC()
	err := withImmediateWrite(ctx, s.db, "append chat compaction", func(conn *sql.Conn) error {
		t := table.ChatCompactions
		row := model.ChatCompactions{
			ID:                     cp.ID,
			ConversationID:         cp.ConversationID,
			FromSequence:           cp.FromSequence,
			ThroughSequence:        cp.ThroughSequence,
			Summary:                cp.Summary,
			Strategy:               cp.Strategy,
			SummaryBotID:           optionalStringPtr(cp.SummaryBotID),
			RedactionPolicyVersion: cp.RedactionPolicyVersion,
			CreatedAt:              formatStoredTime(cp.CreatedAt),
		}
		return execStatement(ctx, conn, "insert chat compaction", t.INSERT(t.AllColumns).MODEL(row))
	})
	if err != nil {
		return chat.CompactionCheckpoint{}, err
	}
	return cp, nil
}

func (s chatStore) LatestCompaction(ctx context.Context, conversationID string) (chat.CompactionCheckpoint, bool, error) {
	list, err := s.ListCompactions(ctx, conversationID, 1)
	if err != nil {
		return chat.CompactionCheckpoint{}, false, err
	}
	if len(list) == 0 {
		return chat.CompactionCheckpoint{}, false, nil
	}
	return list[0], true, nil
}

func (s chatStore) ListCompactions(ctx context.Context, conversationID string, limit int) ([]chat.CompactionCheckpoint, error) {
	if limit <= 0 {
		limit = 20
	}
	t := table.ChatCompactions
	stmt := jet.SELECT(
		t.ID, t.ConversationID, t.FromSequence, t.ThroughSequence, t.Summary,
		t.Strategy, t.SummaryBotID, t.RedactionPolicyVersion, t.CreatedAt,
	).FROM(t).WHERE(
		t.ConversationID.EQ(jet.String(strings.TrimSpace(conversationID))),
	).ORDER_BY(t.ThroughSequence.DESC(), t.CreatedAt.DESC()).LIMIT(int64(limit))
	query, args := stmt.Sql()
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list chat compactions: %w", err)
	}
	defer rows.Close()
	var out []chat.CompactionCheckpoint
	for rows.Next() {
		cp, err := scanCompaction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat compactions: %w", err)
	}
	return out, nil
}

func (s chatStore) GetThreadSettings(ctx context.Context, projectID, threadID string) (chat.ThreadSettings, bool, error) {
	t := table.ChatThreadSettings
	stmt := jet.SELECT(
		t.ProjectID, t.ThreadID, t.DefaultAddressing, t.DefaultBotID,
		t.ActiveBotsJSON, t.MaxBotHops, t.MaxConcurrentBots, t.ConsecutiveBotHops,
		t.Paused, t.PauseReason, t.PausedAt, t.Version, t.UpdatedAt,
	).FROM(t).WHERE(
		t.ProjectID.EQ(jet.String(strings.TrimSpace(projectID))).
			AND(t.ThreadID.EQ(jet.String(strings.TrimSpace(threadID)))),
	)
	query, args := stmt.Sql()
	settings, err := scanThreadSettings(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return chat.ThreadSettings{}, false, nil
	}
	if err != nil {
		return chat.ThreadSettings{}, false, fmt.Errorf("get chat thread settings: %w", err)
	}
	return settings, true, nil
}

func (s chatStore) UpsertThreadSettings(ctx context.Context, settings chat.ThreadSettings) (chat.ThreadSettings, error) {
	settings.ProjectID = strings.TrimSpace(settings.ProjectID)
	settings.ThreadID = strings.TrimSpace(settings.ThreadID)
	settings.UpdatedAt = settings.UpdatedAt.UTC()
	if settings.PausedAt != nil {
		t := settings.PausedAt.UTC()
		settings.PausedAt = &t
	}
	if settings.Version < 1 {
		settings.Version = 1
	}
	activeJSON, err := marshalOptionalJSON(settings.ActiveBots)
	if err != nil {
		return chat.ThreadSettings{}, fmt.Errorf("marshal active bots: %w", err)
	}

	err = withImmediateWrite(ctx, s.db, "upsert chat thread settings", func(conn *sql.Conn) error {
		t := table.ChatThreadSettings
		row := model.ChatThreadSettings{
			ProjectID:          settings.ProjectID,
			ThreadID:           settings.ThreadID,
			DefaultAddressing:  string(settings.DefaultAddressing),
			DefaultBotID:       optionalStringPtr(string(settings.DefaultBotID)),
			ActiveBotsJSON:     activeJSON,
			MaxBotHops:         int64(settings.MaxBotHops),
			MaxConcurrentBots:  int64(settings.MaxConcurrentBots),
			ConsecutiveBotHops: int64(settings.ConsecutiveBotHops),
			Paused:             boolToInt64(settings.Paused),
			PauseReason:        optionalStringPtr(settings.PauseReason),
			PausedAt:           optionalTimePtr(settings.PausedAt),
			Version:            settings.Version,
			UpdatedAt:          formatStoredTime(settings.UpdatedAt),
		}
		stmt := t.INSERT(t.AllColumns).MODEL(row).ON_CONFLICT(t.ProjectID, t.ThreadID).DO_UPDATE(
			jet.SET(
				t.DefaultAddressing.SET(t.EXCLUDED.DefaultAddressing),
				t.DefaultBotID.SET(t.EXCLUDED.DefaultBotID),
				t.ActiveBotsJSON.SET(t.EXCLUDED.ActiveBotsJSON),
				t.MaxBotHops.SET(t.EXCLUDED.MaxBotHops),
				t.MaxConcurrentBots.SET(t.EXCLUDED.MaxConcurrentBots),
				t.ConsecutiveBotHops.SET(t.EXCLUDED.ConsecutiveBotHops),
				t.Paused.SET(t.EXCLUDED.Paused),
				t.PauseReason.SET(t.EXCLUDED.PauseReason),
				t.PausedAt.SET(t.EXCLUDED.PausedAt),
				t.Version.SET(t.EXCLUDED.Version),
				t.UpdatedAt.SET(t.EXCLUDED.UpdatedAt),
			),
		)
		return execStatement(ctx, conn, "upsert chat thread settings", stmt)
	})
	if err != nil {
		return chat.ThreadSettings{}, err
	}
	return settings, nil
}

func scanConversation(s rowScanner) (chat.Conversation, error) {
	var conv chat.Conversation
	var mode, createdAt, updatedAt string
	var projectID, threadID, dmBotID sql.NullString
	if err := s.Scan(&conv.ID, &mode, &projectID, &threadID, &dmBotID, &createdAt, &updatedAt); err != nil {
		return chat.Conversation{}, err
	}
	cTime, err := parseProjectStateTime(createdAt, "chat_conversations.created_at")
	if err != nil {
		return chat.Conversation{}, err
	}
	uTime, err := parseProjectStateTime(updatedAt, "chat_conversations.updated_at")
	if err != nil {
		return chat.Conversation{}, err
	}
	conv.Mode = chat.ConversationMode(mode)
	conv.ProjectID = projectID.String
	conv.ThreadID = threadID.String
	conv.DMBotID = bots.BotID(dmBotID.String)
	conv.CreatedAt = cTime
	conv.UpdatedAt = uTime
	return conv, nil
}

func scanMessage(s rowScanner) (chat.Message, error) {
	var msg chat.Message
	var authorKind, createdAt string
	var mentionsJSON, targetsJSON, slashCmd, sessionID, runID, collapsibleJSON sql.NullString
	var hopDepth int64
	if err := s.Scan(
		&msg.ID, &msg.ConversationID, &msg.Sequence, &authorKind, &msg.AuthorID, &msg.Content,
		&mentionsJSON, &targetsJSON, &slashCmd, &hopDepth,
		&sessionID, &runID, &collapsibleJSON, &msg.RedactionPolicyVersion, &createdAt,
	); err != nil {
		return chat.Message{}, err
	}
	cTime, err := parseProjectStateTime(createdAt, "chat_messages.created_at")
	if err != nil {
		return chat.Message{}, err
	}
	msg.AuthorKind = chat.AuthorKind(authorKind)
	msg.SlashCommand = slashCmd.String
	msg.HopDepth = int(hopDepth)
	msg.SessionID = sessionID.String
	msg.RunID = runID.String
	msg.CreatedAt = cTime
	if mentionsJSON.Valid && mentionsJSON.String != "" {
		if err := json.Unmarshal([]byte(mentionsJSON.String), &msg.Mentions); err != nil {
			return chat.Message{}, fmt.Errorf("decode mentions_json: %w", err)
		}
	}
	if targetsJSON.Valid && targetsJSON.String != "" {
		if err := json.Unmarshal([]byte(targetsJSON.String), &msg.TargetBots); err != nil {
			return chat.Message{}, fmt.Errorf("decode target_bots_json: %w", err)
		}
	}
	if collapsibleJSON.Valid && collapsibleJSON.String != "" {
		if err := json.Unmarshal([]byte(collapsibleJSON.String), &msg.Collapsible); err != nil {
			return chat.Message{}, fmt.Errorf("decode collapsible_json: %w", err)
		}
	}
	return msg, nil
}

func scanAttachment(s rowScanner) (chat.Attachment, error) {
	var att chat.Attachment
	var kind, createdAt string
	var messageID sql.NullString
	if err := s.Scan(
		&att.ID, &att.ConversationID, &messageID, &att.FileName, &att.MediaType,
		&kind, &att.SizeBytes, &att.ContentHash, &att.StorageURI, &createdAt,
	); err != nil {
		return chat.Attachment{}, err
	}
	cTime, err := parseProjectStateTime(createdAt, "chat_attachments.created_at")
	if err != nil {
		return chat.Attachment{}, err
	}
	att.MessageID = messageID.String
	att.Kind = chat.AttachmentKind(kind)
	att.CreatedAt = cTime
	return att, nil
}

func scanCompaction(s rowScanner) (chat.CompactionCheckpoint, error) {
	var cp chat.CompactionCheckpoint
	var summaryBotID sql.NullString
	var createdAt string
	if err := s.Scan(
		&cp.ID, &cp.ConversationID, &cp.FromSequence, &cp.ThroughSequence,
		&cp.Summary, &cp.Strategy, &summaryBotID, &cp.RedactionPolicyVersion, &createdAt,
	); err != nil {
		return chat.CompactionCheckpoint{}, err
	}
	cTime, err := parseProjectStateTime(createdAt, "chat_compactions.created_at")
	if err != nil {
		return chat.CompactionCheckpoint{}, err
	}
	cp.SummaryBotID = summaryBotID.String
	cp.CreatedAt = cTime
	return cp, nil
}

func scanThreadSettings(s rowScanner) (chat.ThreadSettings, error) {
	var st chat.ThreadSettings
	var defAddr, updatedAt string
	var defBot, activeJSON, pauseReason, pausedAt sql.NullString
	var maxHops, maxConc, consecHops, paused int64
	if err := s.Scan(
		&st.ProjectID, &st.ThreadID, &defAddr, &defBot,
		&activeJSON, &maxHops, &maxConc, &consecHops,
		&paused, &pauseReason, &pausedAt, &st.Version, &updatedAt,
	); err != nil {
		return chat.ThreadSettings{}, err
	}
	uTime, err := parseProjectStateTime(updatedAt, "chat_thread_settings.updated_at")
	if err != nil {
		return chat.ThreadSettings{}, err
	}
	pTime, err := parseOptionalProjectStateTime(pausedAt, "chat_thread_settings.paused_at")
	if err != nil {
		return chat.ThreadSettings{}, err
	}
	st.DefaultAddressing = chat.DefaultAddressingMode(defAddr)
	st.DefaultBotID = bots.BotID(defBot.String)
	st.MaxBotHops = int(maxHops)
	st.MaxConcurrentBots = int(maxConc)
	st.ConsecutiveBotHops = int(consecHops)
	st.Paused = paused != 0
	st.PauseReason = pauseReason.String
	st.PausedAt = pTime
	st.UpdatedAt = uTime
	if activeJSON.Valid && activeJSON.String != "" {
		if err := json.Unmarshal([]byte(activeJSON.String), &st.ActiveBots); err != nil {
			return chat.ThreadSettings{}, fmt.Errorf("decode active_bots_json: %w", err)
		}
	}
	return st, nil
}

func marshalOptionalJSON[T any](items []T) (*string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	data, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	s := string(data)
	return &s, nil
}
