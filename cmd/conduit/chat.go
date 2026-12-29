package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appprojects "github.com/MartinAndreev/conduit/internal/app/projects"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func projectSettingsAt(dataDir string) *appprojects.SettingsStore {
	return appprojects.NewSettingsStore(filepath.Join(dataDir, "project-settings.json"))
}

func (c cliDeps) openLocalChatService(ctx context.Context) (*appchat.Service, *turso.Store, error) {
	home, err := c.homeDir()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve home directory: %w", err)
	}
	dataDir := filepath.Join(home, ".conduit")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create conduit data dir: %w", err)
	}
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		return nil, nil, fmt.Errorf("open conduit state db: %w", err)
	}
	botsSvc := buildBotsService(dataDir, store, nil, nil)
	chatSvc := appchat.NewService(appchat.Service{
		Store:    store.Chat(),
		Blobs:    chatinfra.NewAttachmentStore(dataDir),
		Bots:     botsSvc,
		Defaults: projectSettingsAt(dataDir),
	})
	return chatSvc, store, nil
}

func (c cliDeps) chatCommand(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(c.stderr, "Usage: conduit chat <group|dm|home|send|attach|messages|compact|slash|settings|pause|stop|resume> [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	switch args[0] {
	case "group":
		return c.chatOpenGroupCommand(ctx, args[1:])
	case "dm":
		return c.chatOpenDMCommand(ctx, args[1:])
	case "home":
		return c.chatOpenHomeCommand(ctx, args[1:])
	case "send":
		return c.chatSendCommand(ctx, args[1:])
	case "attach":
		return c.chatAttachCommand(ctx, args[1:])
	case "messages":
		return c.chatMessagesCommand(ctx, args[1:])
	case "compact":
		return c.chatCompactCommand(ctx, args[1:])
	case "slash":
		return c.chatSlashCommand(ctx, args[1:])
	case "settings":
		return c.chatSettingsCommand(ctx, args[1:])
	case "pause":
		return c.chatPauseCommand(ctx, args[1:], false)
	case "stop":
		return c.chatPauseCommand(ctx, args[1:], true)
	case "resume":
		return c.chatResumeCommand(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "unsupported chat command: %s\n", args[0])
		return 2
	}
}

func (c cliDeps) chatOpenGroupCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat group", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project identifier")
	threadID := fs.String("thread", "", "thread identifier")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	conv, err := svc.OpenGroupChat(ctx, *projectID, *threadID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(conv)
}

func (c cliDeps) chatOpenDMCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat dm", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project identifier")
	threadID := fs.String("thread", "", "thread identifier")
	botID := fs.String("bot", "", "target bot id (e.g. architect or @architect)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	conv, err := svc.OpenThreadDM(ctx, *projectID, *threadID, *botID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(conv)
}

func (c cliDeps) chatOpenHomeCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat home", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	botID := fs.String("bot", "", "target bot id for Global Bot Home Chat")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	conv, err := svc.OpenGlobalHomeChat(ctx, *botID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(conv)
}

func (c cliDeps) chatSendCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat send", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	convID := fs.String("conversation", "", "conversation id")
	author := fs.String("author", "human", "author id")
	text := fs.String("text", "", "message content or /slash command")
	var attachIDs stringListFlag
	fs.Var(&attachIDs, "attachment", "attachment id (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	res, err := svc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: *convID,
		AuthorID:       *author,
		Content:        *text,
		AttachmentIDs:  attachIDs,
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(res)
}

func (c cliDeps) chatAttachCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat attach", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	convID := fs.String("conversation", "", "conversation id")
	filePath := fs.String("file", "", "local file path to attach")
	mediaType := fs.String("media-type", "", "optional MIME media type override")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*filePath) == "" {
		fmt.Fprintln(c.stderr, "--file is required")
		return 2
	}
	f, err := os.Open(*filePath)
	if err != nil {
		fmt.Fprintf(c.stderr, "open attachment file: %v\n", err)
		return 1
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, domainchat.DefaultMaxImageBytes+1))
	if err != nil {
		fmt.Fprintf(c.stderr, "read attachment file: %v\n", err)
		return 1
	}
	if int64(len(data)) > domainchat.DefaultMaxImageBytes {
		fmt.Fprintf(c.stderr, "%v: file exceeds maximum allowed attachment size (%d bytes)\n", domainchat.ErrAttachmentTooLarge, domainchat.DefaultMaxImageBytes)
		return 1
	}
	mt := strings.TrimSpace(*mediaType)
	if mt == "" {
		mt = mime.TypeByExtension(filepath.Ext(*filePath))
	}

	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	att, err := svc.UploadAttachment(ctx, appchat.UploadAttachmentRequest{
		ConversationID: *convID,
		FileName:       filepath.Base(*filePath),
		MediaType:      mt,
		Data:           data,
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(att)
}

func (c cliDeps) chatMessagesCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat messages", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	convID := fs.String("conversation", "", "conversation id")
	afterSeq := fs.Int64("after", 0, "return messages after sequence number")
	limit := fs.Int("limit", 100, "maximum number of messages")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	msgs, err := svc.ListMessages(ctx, *convID, *afterSeq, *limit)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(map[string]any{"messages": msgs})
}

func (c cliDeps) chatCompactCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat compact", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	convID := fs.String("conversation", "", "conversation id")
	keepRecent := fs.Int("keep", 0, "number of most-recent messages to keep verbatim")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	res, err := svc.CompactConversation(ctx, appchat.CompactRequest{
		ConversationID: *convID,
		KeepRecent:     *keepRecent,
		Explicit:       true,
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(res)
}

func (c cliDeps) chatSlashCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat slash", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	mode := fs.String("mode", string(domainchat.ModeGroup), "conversation mode: group|thread_dm|global_home")
	projectID := fs.String("project", "", "optional project id")
	repoRoot := fs.String("repo", "", "optional repository root path")
	prefix := fs.String("prefix", "", "optional command prefix filter")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	items, err := svc.ListSlashCommands(ctx, appchat.SlashPaletteRequest{
		Mode:      domainchat.ConversationMode(strings.TrimSpace(*mode)),
		ProjectID: *projectID,
		RepoRoot:  *repoRoot,
		Prefix:    *prefix,
	})
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(map[string]any{"commands": items})
}

func (c cliDeps) chatSettingsCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat settings", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project identifier")
	threadID := fs.String("thread", "", "thread identifier")
	defaultMode := fs.String("default-addressing", "", "default addressing when no @tag: all|explicit_only|default_bot")
	defaultBot := fs.String("default-bot", "", "default bot id for default_bot mode")
	maxHops := fs.Int("max-hops", 0, "max consecutive bot-to-bot hops (1..50)")
	maxConc := fs.Int("max-concurrent", 0, "max active bots per thread (1..16)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	if *defaultMode == "" && *defaultBot == "" && *maxHops == 0 && *maxConc == 0 {
		st, err := svc.GetThreadSettings(ctx, *projectID, *threadID)
		if err != nil {
			fmt.Fprintln(c.stderr, err)
			return 1
		}
		return c.writeJSONOut(st)
	}

	req := appchat.UpdateThreadSettingsRequest{
		ProjectID: *projectID,
		ThreadID:  *threadID,
	}
	if *defaultMode != "" {
		m := domainchat.DefaultAddressingMode(*defaultMode)
		req.DefaultAddressing = &m
	}
	if *defaultBot != "" {
		b := domainbots.BotID(*defaultBot)
		req.DefaultBotID = &b
	}
	if *maxHops > 0 {
		req.MaxBotHops = maxHops
	}
	if *maxConc > 0 {
		req.MaxConcurrentBots = maxConc
	}
	st, err := svc.UpdateThreadSettings(ctx, req)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(st)
}

func (c cliDeps) chatPauseCommand(ctx context.Context, args []string, stop bool) int {
	name := "conduit chat pause"
	if stop {
		name = "conduit chat stop"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project identifier")
	threadID := fs.String("thread", "", "thread identifier")
	reason := fs.String("reason", "", "pause/stop reason")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	st, canceled, err := svc.PauseThread(ctx, *projectID, *threadID, *reason, stop)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(map[string]any{"settings": st, "canceled_turns": canceled})
}

func (c cliDeps) chatResumeCommand(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("conduit chat resume", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	projectID := fs.String("project", "", "project identifier")
	threadID := fs.String("thread", "", "thread identifier")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	svc, store, err := c.openLocalChatService(ctx)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	defer store.Close()

	st, err := svc.ResumeThread(ctx, *projectID, *threadID)
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return c.writeJSONOut(st)
}

func (c cliDeps) writeJSONOut(v any) int {
	enc := json.NewEncoder(c.stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(c.stderr, err)
		return 1
	}
	return 0
}
