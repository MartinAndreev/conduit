package daemon

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appautomations "github.com/MartinAndreev/conduit/internal/app/automations"
	appawake "github.com/MartinAndreev/conduit/internal/app/awake"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	applsp "github.com/MartinAndreev/conduit/internal/app/lsp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	apppullrequests "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	appremote "github.com/MartinAndreev/conduit/internal/app/remote"
	appresources "github.com/MartinAndreev/conduit/internal/app/resources"
	appretention "github.com/MartinAndreev/conduit/internal/app/retention"
	appschedules "github.com/MartinAndreev/conduit/internal/app/schedules"
	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
	appvoice "github.com/MartinAndreev/conduit/internal/app/voice"
	appwatchers "github.com/MartinAndreev/conduit/internal/app/watchers"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

const (
	DefaultShutdownTimeout = 5 * time.Second
	DefaultListenAddr      = "127.0.0.1:0"
)

// ErrProjectsUnavailable reports that the daemon has no configured project catalog service.
var ErrProjectsUnavailable = errors.New("project catalog service is not configured")

// ErrBotsUnavailable reports that the daemon has no configured bots service.
var ErrBotsUnavailable = errors.New("bots service is not configured")

// ErrChatUnavailable reports that the daemon has no configured chat service.
var ErrChatUnavailable = errors.New("chat service is not configured")

// ErrApprovalsUnavailable reports that the daemon has no configured approvals service.
var ErrApprovalsUnavailable = errors.New("approvals service is not configured")

// ErrAssistantUnavailable reports that the daemon has no configured assistant service.
var ErrAssistantUnavailable = errors.New("assistant service is not configured")

// ErrThreadsUnavailable reports that the daemon has no configured threads/worktrees service.
var ErrThreadsUnavailable = errors.New("threads service is not configured")

// ErrWorkbenchUnavailable reports that the daemon has no configured workbench CQRS handlers.
var ErrWorkbenchUnavailable = errors.New("workbench service is not configured")

// ErrTerminalsUnavailable reports that the daemon has no configured PTY terminal service.
var ErrTerminalsUnavailable = errors.New("terminal service is not configured")

// ErrLSPUnavailable reports that the daemon has no configured LSP bridge service.
var ErrLSPUnavailable = errors.New("lsp service is not configured")

// ErrBrowserUnavailable reports that the daemon has no configured embedded CDP browser service.
var ErrBrowserUnavailable = errors.New("browser service is not configured")

// ErrPluginsUnavailable reports that the daemon has no configured 3-layer plugin platform service.
var ErrPluginsUnavailable = errors.New("plugin platform service is not configured")

// ErrCredentialsUnavailable reports that the daemon has no configured OS Keychain credentials service.
var ErrCredentialsUnavailable = errors.New("credentials service is not configured")

// ErrPullRequestsUnavailable reports that the daemon has no configured PR/MR integration service.
var ErrPullRequestsUnavailable = errors.New("pull requests service is not configured")

// ErrVisualsUnavailable reports that the daemon has no configured inline chat visuals service.
var ErrVisualsUnavailable = errors.New("visuals service is not configured")

// ErrKanbanUnavailable reports that the daemon has no configured Kanban board service.
var ErrKanbanUnavailable = errors.New("kanban service is not configured")

// ErrPMUnavailable reports that the daemon has no configured PM Story Viewer service.
var ErrPMUnavailable = errors.New("pm service is not configured")

// ErrSchedulesUnavailable reports that the daemon has no configured scheduled tasks service.
var ErrSchedulesUnavailable = errors.New("schedules service is not configured")

// ErrAutomationsUnavailable reports that the daemon has no configured event-driven automations service.
var ErrAutomationsUnavailable = errors.New("automations service is not configured")

// ErrRemoteUnavailable reports that the daemon has no configured optional Tailscale remote service.
var ErrRemoteUnavailable = errors.New("remote access service is not configured")

// ErrWatchersUnavailable reports that the daemon has no configured agent watchers service.
var ErrWatchersUnavailable = errors.New("watchers service is not configured")

// ErrUpdatesUnavailable reports that the daemon has no configured update service.
var ErrUpdatesUnavailable = errors.New("update service is not configured")

// LockHandle represents an acquired exclusive single-writer lock on ~/.conduit.
type LockHandle interface {
	PrepareUnixSocket(context.Context) (string, error)
	PublishDescriptor(context.Context, domain.RuntimeInfo) error
	CleanupArtifacts(context.Context) error
	Release() error
}

// LockAcquirer acquires the single-writer lock for the configured data directory.
type LockAcquirer interface {
	Acquire(context.Context) (LockHandle, error)
}

// TransportEndpoints reports the actual bound local listener addresses.
type TransportEndpoints struct {
	UnixSocket string
	HTTPURL    string
}

// Transport binds and drains the daemon's HTTP + WebSocket listeners.
type Transport interface {
	Start(ctx context.Context, unixSocketPath string, listenAddr string) (TransportEndpoints, error)
	Shutdown(ctx context.Context) error
}

// ProjectCatalog matches the subset of internal/app/projects.Service exposed by the daemon.
type ProjectCatalog interface {
	ReadCatalog(context.Context) (projects.Catalog, error)
	RegisterLocalProject(context.Context, string, string) (projects.RegistrationOutcome, error)
	RestoreLastProject(context.Context, projectdomain.ApplicationID) (projects.RestoreOutcome, error)
	RecordOpenedProject(context.Context, projectdomain.ApplicationID, projectdomain.ID) (projects.OpenedOutcome, error)
}

// HealthStatus aliases domain.HealthStatus for callers of internal/app/daemon.
type HealthStatus = domain.HealthStatus

// StartupState aliases domain.StartupState for callers of internal/app/daemon.
type StartupState = domain.StartupState

// MCPRuntime is the optional daemon-owned capability-scoped MCP session runtime
// drained during bounded graceful shutdown before lock artifacts are cleaned up.
type MCPRuntime interface {
	Shutdown(context.Context) error
}

// BotsService matches the subset of internal/app/bots.Service exposed by the daemon.
type BotsService interface {
	ListBots(ctx context.Context, ref appbots.ProjectRef) ([]domainbots.EffectiveBotProfile, error)
	GetBot(ctx context.Context, rawBotID string, ref appbots.ProjectRef) (domainbots.EffectiveBotProfile, error)
	ListGroups(ctx context.Context, ref appbots.ProjectRef) ([]domainbots.BotGroup, error)
	ListSkills(ctx context.Context, ref appbots.ProjectRef) ([]domainbots.Skill, error)
	ListSkillsForBot(ctx context.Context, rawBotID string, ref appbots.ProjectRef) ([]domainbots.Skill, error)
	UpdateBotSoul(ctx context.Context, req appbots.UpdateBotSoulRequest) (appbots.UpdateBotSoulResult, error)
	UpsertUserBot(ctx context.Context, req appbots.UpsertUserBotRequest) (domainbots.EffectiveBotProfile, error)
	SetBotEnabled(ctx context.Context, botID string, enabled bool, ref appbots.ProjectRef) (domainbots.EffectiveBotProfile, error)
	DeleteUserBot(ctx context.Context, rawBotID string) error
	UpsertUserSkill(ctx context.Context, req appbots.UpsertUserSkillRequest) (domainbots.Skill, string, error)
	ReadBotMemory(ctx context.Context, rawBotID string, scope domainbots.MemoryScope, projectID string) (domainbots.BotMemoryDocument, error)
	UpdateBotMemory(ctx context.Context, req appbots.UpdateBotMemoryRequest) (appbots.UpdateBotMemoryResult, error)
	ListBotMemoryHistory(ctx context.Context, rawBotID string, scope domainbots.MemoryScope, projectID string, limit int) ([]domainbots.BotMemoryRevision, error)
	RollbackBotMemory(ctx context.Context, req appbots.RollbackBotMemoryRequest) (appbots.UpdateBotMemoryResult, error)
	InspectRepoTrust(ctx context.Context, ref appbots.ProjectRef) (appbots.RepoTrustInspection, error)
	ApproveRepoTrust(ctx context.Context, req appbots.ApproveRepoTrustRequest) (appbots.RepoTrustInspection, error)
	RevokeRepoTrust(ctx context.Context, ref appbots.ProjectRef) (appbots.RepoTrustInspection, error)
	GetLocalMappings(ctx context.Context) (domainbots.LocalMappingConfig, error)
	SetLocalMappings(ctx context.Context, cfg domainbots.LocalMappingConfig) (domainbots.LocalMappingConfig, error)
}

// ChatService matches the subset of internal/app/chat.Service exposed by the daemon.
type ChatService interface {
	OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error)
	OpenThreadDM(ctx context.Context, projectID, threadID, rawBotID string) (domainchat.Conversation, error)
	OpenGlobalHomeChat(ctx context.Context, rawBotID string) (domainchat.Conversation, error)
	GetConversation(ctx context.Context, conversationID string) (domainchat.Conversation, error)
	ListMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]domainchat.Message, error)
	ListMessagesPage(ctx context.Context, conversationID string, beforeSeq int64, limit int) ([]domainchat.Message, bool, error)
	ListGlobalHomeConversations(ctx context.Context) ([]domainchat.Conversation, error)
	GetThreadSettings(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	UpdateThreadSettings(ctx context.Context, req appchat.UpdateThreadSettingsRequest) (domainchat.ThreadSettings, error)
	GetThreadSnapshot(ctx context.Context, projectID, threadID string, messageLimit int) (appchat.ThreadSnapshot, error)
	PauseThread(ctx context.Context, projectID, threadID, reason string, cancelActive bool) (domainchat.ThreadSettings, int, error)
	ResumeThread(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	PauseGlobal(reason string, cancelActive bool) (appchat.GlobalPauseState, int)
	ResumeGlobal() appchat.GlobalPauseState
	UploadAttachment(ctx context.Context, req appchat.UploadAttachmentRequest) (domainchat.Attachment, error)
	ReadAttachment(ctx context.Context, attachmentID string) (domainchat.Attachment, []byte, error)
	ListSlashCommands(ctx context.Context, req appchat.SlashPaletteRequest) ([]domainchat.SlashCommandItem, error)
	CompactConversation(ctx context.Context, req appchat.CompactRequest) (appchat.CompactResult, error)
	SuggestNextPrompt(ctx context.Context, req appchat.SuggestNextPromptRequest) (appchat.SuggestNextPromptResult, error)
	ExtractThreadMemories(ctx context.Context, req appchat.ExtractThreadMemoriesRequest) (appchat.ExtractThreadMemoriesResult, error)
	SendMessage(ctx context.Context, req appchat.SendMessageRequest) (appchat.SendMessageResult, error)
	StopConversation(ctx context.Context, conversationID string) (int, error)
	GetConversationModel(ctx context.Context, conversationID string) (domainchat.ConversationModelView, error)
	SetConversationModel(ctx context.Context, req appchat.SetConversationModelRequest) (domainchat.ConversationModelView, error)
	ResetConversationModel(ctx context.Context, conversationID string) (domainchat.ConversationModelView, error)
	GetConversationContext(ctx context.Context, conversationID string) (domainchat.ConversationContextView, error)
	AskBot(ctx context.Context, req mcptools.AskBotRequest) (mcptools.AskBotResult, error)
	Shutdown(ctx context.Context) error
}

// ApprovalsService matches the subset of internal/app/approvals.Service exposed by the daemon.
type ApprovalsService interface {
	GetApproval(ctx context.Context, id string) (domainapprovals.ApprovalCard, error)
	ListApprovals(ctx context.Context, filter domainapprovals.ApprovalFilter) ([]domainapprovals.ApprovalCard, error)
	Approve(ctx context.Context, req appapprovals.ApproveRequest) (appapprovals.ResolveResult, error)
	Dismiss(ctx context.Context, req appapprovals.DismissRequest) (appapprovals.ResolveResult, error)
	ListNotifications(ctx context.Context, filter domainapprovals.NotificationFilter) ([]domainapprovals.Notification, error)
	MarkNotificationRead(ctx context.Context, id string) (domainapprovals.Notification, error)
	DismissNotification(ctx context.Context, id string) (domainapprovals.Notification, error)
}

// AssistantService matches the subset of internal/app/assistant.Service exposed by the daemon.
type AssistantService interface {
	SummarizeThread(ctx context.Context, projectID, threadID string, messageLimit int) (appassistant.SummarizeThreadResult, error)
	PingBot(ctx context.Context, req appassistant.PingBotRequest) (appassistant.PingBotResult, error)
	DeferTask(ctx context.Context, req appassistant.DeferTaskRequest) (domainassistant.DeferredTask, error)
	GetDeferredTask(ctx context.Context, id string) (domainassistant.DeferredTask, error)
	ListDeferredTasks(ctx context.Context, filter domainassistant.DeferredTaskFilter) ([]domainassistant.DeferredTask, error)
	CancelDeferredTask(ctx context.Context, id, reason string) (domainassistant.DeferredTask, error)
	Shutdown(ctx context.Context) error
}

// ThreadsService matches the subset of internal/app/threads.Service exposed by the daemon.
type ThreadsService interface {
	CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error)
	GetThread(ctx context.Context, projectID, threadID string) (appthreads.ThreadDetail, error)
	ListThreads(ctx context.Context, filter domainthreads.ThreadFilter) ([]domainthreads.Thread, error)
	PromoteThread(ctx context.Context, req appthreads.PromoteThreadRequest) (appthreads.PromoteThreadResult, error)
	ArchiveThread(ctx context.Context, projectID, threadID string) (appthreads.ArchiveThreadResult, error)
	ListThreadWorktrees(ctx context.Context, projectID, threadID string) ([]domainthreads.WorktreeView, error)
	EnsureIntegrationWorktree(ctx context.Context, req appthreads.EnsureIntegrationWorktreeRequest) (domainthreads.WorktreeView, error)
	CreateChildWorktree(ctx context.Context, req appthreads.CreateChildWorktreeRequest) (domainthreads.WorktreeView, error)
	MergeBackChildWorktree(ctx context.Context, req appthreads.MergeBackRequest) (appthreads.MergeBackResult, error)
	DeleteWorktree(ctx context.Context, req appthreads.DeleteWorktreeRequest) (appthreads.DeleteWorktreeResult, error)
	ReconcileProjectWorktrees(ctx context.Context, projectID, repoRootOverride string) (appthreads.ReconcileReport, error)
	SetProjectWorktreePolicy(projectID string, policy domainthreads.ProjectWorktreePolicy) error
}

// Config injects ports and bounds for one daemon instance.
type Config struct {
	Locker          LockAcquirer
	OnLockAcquired  func(context.Context) error
	Startup         StartupInitializer
	Projects        ProjectCatalog
	Bots            BotsService
	Chat            ChatService
	Approvals       ApprovalsService
	Assistant       AssistantService
	Threads         ThreadsService
	Workbench       *appworkspace.Workbench
	Terminals       *appterminal.Service
	LSP             *applsp.Service
	Browser         *appbrowser.Service
	Credentials     *appcredentials.Service
	Plugins         *appplugins.Service
	Visuals         *appvisuals.Service
	Kanban          *appkanban.Service
	PullRequests    *apppullrequests.Service
	PM              *apppm.Service
	Schedules       *appschedules.Service
	Automations     *appautomations.Service
	Remote          *appremote.Service
	Resources       *appresources.Service
	Awake           *appawake.Service
	Voice           *appvoice.Service
	Watchers        *appwatchers.Service
	Updates         *appupdates.Service
	MCPRuntime      MCPRuntime
	ListenAddr      string
	ShutdownTimeout time.Duration
	BusOptions      eventbus.Options
	Now             func() time.Time
	Random          io.Reader
}

// Service owns one headless Conduit daemon instance from lock acquisition
// through bounded graceful shutdown.
type Service struct {
	locker          LockAcquirer
	onLockAcquired  func(context.Context) error
	projects        ProjectCatalog
	projectSettings *projects.SettingsStore
	bots            BotsService
	chat            ChatService
	approvals       ApprovalsService
	assistant       AssistantService
	threads         ThreadsService
	workbench       *appworkspace.Workbench
	terminals       *appterminal.Service
	lsp             *applsp.Service
	browser         *appbrowser.Service
	credentials     *appcredentials.Service
	plugins         *appplugins.Service
	visuals         *appvisuals.Service
	kanban          *appkanban.Service
	pullRequests    *apppullrequests.Service
	pm              *apppm.Service
	schedules       *appschedules.Service
	automations     *appautomations.Service
	remote          *appremote.Service
	resources       *appresources.Service
	retention       *appretention.Service
	awake           *appawake.Service
	voice           *appvoice.Service
	watchers        *appwatchers.Service
	updates         *appupdates.Service
	mcp             MCPRuntime
	listenAddr      string
	shutdownTimeout time.Duration
	now             func() time.Time
	random          io.Reader

	bus       *eventbus.Bus
	processes *ProcessRegistry
	startup   *StartupCoordinator

	mu           sync.Mutex
	state        domain.State
	info         domain.RuntimeInfo
	lockHandle   LockHandle
	transport    Transport
	closers      []io.Closer
	shutdownDone chan struct{}
	report       domain.ShutdownReport
	runCtx       context.Context
	runCancel    context.CancelFunc
}

// New constructs a daemon Service in StateStarting. Call Start to acquire the
// single-writer lock, bind listeners, and publish daemon.json.
func New(cfg Config) (*Service, error) {
	if cfg.Locker == nil {
		return nil, errors.New("daemon locker dependency is required")
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	randReader := cfg.Random
	if randReader == nil {
		randReader = rand.Reader
	}
	listenAddr := cfg.ListenAddr
	if listenAddr == "" {
		listenAddr = DefaultListenAddr
	}
	timeout := cfg.ShutdownTimeout
	if timeout <= 0 {
		timeout = DefaultShutdownTimeout
	}

	rawID, err := id.New("daemon")
	if err != nil {
		return nil, err
	}
	token, err := generateAuthToken(randReader)
	if err != nil {
		return nil, err
	}
	instanceID := domain.InstanceID(rawID)
	busOpts := cfg.BusOptions
	if busOpts.Now == nil {
		busOpts.Now = nowFn
	}
	bus := eventbus.New(instanceID, busOpts)
	processes := NewProcessRegistry()
	startupCoord := NewStartupCoordinator(cfg.Startup, bus, processes)
	runCtx, runCancel := context.WithCancel(context.Background())

	return &Service{
		locker:          cfg.Locker,
		onLockAcquired:  cfg.OnLockAcquired,
		projects:        cfg.Projects,
		bots:            cfg.Bots,
		chat:            cfg.Chat,
		approvals:       cfg.Approvals,
		assistant:       cfg.Assistant,
		threads:         cfg.Threads,
		workbench:       cfg.Workbench,
		terminals:       cfg.Terminals,
		lsp:             cfg.LSP,
		browser:         cfg.Browser,
		credentials:     cfg.Credentials,
		plugins:         cfg.Plugins,
		visuals:         cfg.Visuals,
		kanban:          cfg.Kanban,
		pullRequests:    cfg.PullRequests,
		pm:              cfg.PM,
		schedules:       cfg.Schedules,
		automations:     cfg.Automations,
		remote:          cfg.Remote,
		resources:       cfg.Resources,
		awake:           cfg.Awake,
		voice:           cfg.Voice,
		watchers:        cfg.Watchers,
		updates:         cfg.Updates,
		mcp:             cfg.MCPRuntime,
		listenAddr:      listenAddr,
		shutdownTimeout: timeout,
		now:             nowFn,
		random:          randReader,
		bus:             bus,
		processes:       processes,
		startup:         startupCoord,
		state:           domain.StateStarting,
		info: domain.RuntimeInfo{
			InstanceID: instanceID,
			PID:        os.Getpid(),
			AuthToken:  token,
		},
		shutdownDone: make(chan struct{}),
		runCtx:       runCtx,
		runCancel:    runCancel,
	}, nil
}

// Bus returns the daemon's monotonic cursor event hub.
func (s *Service) Bus() *eventbus.Bus { return s.bus }

// Processes returns the daemon's bounded process cleanup registry.
func (s *Service) Processes() *ProcessRegistry { return s.processes }

// Startup returns the daemon's startup coordinator.
func (s *Service) Startup() *StartupCoordinator { return s.startup }

// MCP returns the daemon's optional MCP session runtime.
func (s *Service) MCP() MCPRuntime { return s.mcp }

// Bots returns the daemon's optional bots service.
func (s *Service) Bots() BotsService {
	var b BotsService
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		b = s.bots
		return nil
	})
	return b
}

// SetBots attaches or replaces the bots service before Start (useful when the
// bots service publishes live events onto s.Bus()).
func (s *Service) SetBots(b BotsService) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.bots = b
		return nil
	})
}

// Chat returns the daemon's optional group-chat / DM / loop-guard service.
func (s *Service) Chat() ChatService {
	var c ChatService
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		c = s.chat
		return nil
	})
	return c
}

// SetChat attaches or replaces the chat service during daemon initialization.
func (s *Service) SetChat(c ChatService) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.chat = c
		return nil
	})
}

// ProjectSettings returns the per-project settings store (display name, git defaults, PM mappings).
func (s *Service) ProjectSettings() *projects.SettingsStore {
	var ps *projects.SettingsStore
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		ps = s.projectSettings
		return nil
	})
	return ps
}

// SetProjectSettings attaches the per-project settings store during initialization.
func (s *Service) SetProjectSettings(ps *projects.SettingsStore) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.projectSettings = ps
		return nil
	})
}

// Approvals returns the daemon's optional approvals and notifications service.
func (s *Service) Approvals() ApprovalsService {
	var a ApprovalsService
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		a = s.approvals
		return nil
	})
	return a
}

// SetApprovals attaches or replaces the approvals service during initialization.
func (s *Service) SetApprovals(a ApprovalsService) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.approvals = a
		return nil
	})
}

// Assistant returns the daemon's optional @assistant orchestrator service.
func (s *Service) Assistant() AssistantService {
	var a AssistantService
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		a = s.assistant
		return nil
	})
	return a
}

// SetAssistant attaches or replaces the assistant service during initialization.
func (s *Service) SetAssistant(a AssistantService) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.assistant = a
		return nil
	})
}

// Threads returns the daemon's optional threads & hybrid worktrees service.
func (s *Service) Threads() ThreadsService {
	var t ThreadsService
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		t = s.threads
		return nil
	})
	return t
}

// SetThreads attaches or replaces the threads service during initialization.
func (s *Service) SetThreads(t ThreadsService) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.threads = t
		return nil
	})
}

// Workbench returns the daemon's optional CQRS Workbench query/command handlers.
func (s *Service) Workbench() *appworkspace.Workbench {
	var w *appworkspace.Workbench
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		w = s.workbench
		return nil
	})
	return w
}

// SetWorkbench attaches or replaces the CQRS Workbench handlers during initialization.
func (s *Service) SetWorkbench(w *appworkspace.Workbench) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.workbench = w
		return nil
	})
}

// Terminals returns the daemon's optional shared PTY terminal service.
func (s *Service) Terminals() *appterminal.Service {
	var t *appterminal.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		t = s.terminals
		return nil
	})
	return t
}

// SetTerminals attaches or replaces the shared PTY terminal service during initialization.
func (s *Service) SetTerminals(t *appterminal.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.terminals = t
		return nil
	})
}

// Resources returns the daemon's optional on-demand Resource Monitor service.
func (s *Service) Resources() *appresources.Service {
	var r *appresources.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		r = s.resources
		return nil
	})
	return r
}

// SetResources attaches or replaces the Resource Monitor service during initialization.
func (s *Service) SetResources(r *appresources.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.resources = r
		return nil
	})
}

// Retention returns the daemon's SQLite storage retention & table-size service.
func (s *Service) Retention() *appretention.Service {
	var r *appretention.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		r = s.retention
		return nil
	})
	return r
}

// SetRetention attaches or replaces the storage retention service during initialization.
func (s *Service) SetRetention(r *appretention.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.retention = r
		return nil
	})
}

// Awake returns the daemon's optional Keep Computer Awake service.
func (s *Service) Awake() *appawake.Service {
	var a *appawake.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		a = s.awake
		return nil
	})
	return a
}

// SetAwake attaches or replaces the Keep Computer Awake service during initialization.
func (s *Service) SetAwake(a *appawake.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.awake = a
		return nil
	})
}

// Voice returns the daemon's optional Experimental Voice Mode service.
func (s *Service) Voice() *appvoice.Service {
	var v *appvoice.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		v = s.voice
		return nil
	})
	return v
}

// SetVoice attaches or replaces the Experimental Voice Mode service during initialization.
func (s *Service) SetVoice(v *appvoice.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.voice = v
		return nil
	})
}

// LSP returns the daemon's optional Go LSP bridge service.
func (s *Service) LSP() *applsp.Service {
	var l *applsp.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		l = s.lsp
		return nil
	})
	return l
}

// SetLSP attaches or replaces the Go LSP bridge service during initialization.
func (s *Service) SetLSP(l *applsp.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.lsp = l
		return nil
	})
}

// Browser returns the daemon's optional embedded CDP browser service.
func (s *Service) Browser() *appbrowser.Service {
	var b *appbrowser.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		b = s.browser
		return nil
	})
	return b
}

// SetBrowser attaches or replaces the embedded CDP browser service during initialization.
func (s *Service) SetBrowser(b *appbrowser.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.browser = b
		return nil
	})
}

// Credentials returns the daemon's optional OS Keychain credentials service.
func (s *Service) Credentials() *appcredentials.Service {
	var c *appcredentials.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		c = s.credentials
		return nil
	})
	return c
}

// SetCredentials attaches or replaces the OS Keychain credentials service during initialization.
func (s *Service) SetCredentials(c *appcredentials.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.credentials = c
		return nil
	})
}

// Plugins returns the daemon's optional 3-layer plugin platform service.
func (s *Service) Plugins() *appplugins.Service {
	var p *appplugins.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		p = s.plugins
		return nil
	})
	return p
}

// SetPlugins attaches or replaces the 3-layer plugin platform service during initialization.
func (s *Service) SetPlugins(p *appplugins.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.plugins = p
		return nil
	})
}

// Visuals returns the daemon's optional inline chat visuals service.
func (s *Service) Visuals() *appvisuals.Service {
	var v *appvisuals.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		v = s.visuals
		return nil
	})
	return v
}

// SetVisuals attaches or replaces the inline chat visuals service during initialization.
func (s *Service) SetVisuals(v *appvisuals.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.visuals = v
		return nil
	})
}

// Kanban returns the Global & Per-Project Kanban board service if configured.
func (s *Service) Kanban() *appkanban.Service {
	var k *appkanban.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		k = s.kanban
		return nil
	})
	return k
}

// SetKanban attaches or replaces the Kanban board service during initialization.
func (s *Service) SetKanban(k *appkanban.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.kanban = k
		return nil
	})
}

// PullRequests returns the GitHub & GitLab PR/MR integration service if configured.
func (s *Service) PullRequests() *apppullrequests.Service {
	var p *apppullrequests.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		p = s.pullRequests
		return nil
	})
	return p
}

// SetPullRequests attaches or replaces the PR/MR integration service during initialization.
func (s *Service) SetPullRequests(p *apppullrequests.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.pullRequests = p
		return nil
	})
}

// PM returns the official PM provider & Story Viewer service if configured.
func (s *Service) PM() *apppm.Service {
	var p *apppm.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		p = s.pm
		return nil
	})
	return p
}

// SetPM attaches or replaces the PM provider service during initialization.
func (s *Service) SetPM(p *apppm.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.pm = p
		return nil
	})
}

// Schedules returns the global & project scheduled tasks service if configured.
func (s *Service) Schedules() *appschedules.Service {
	var sc *appschedules.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		sc = s.schedules
		return nil
	})
	return sc
}

// SetSchedules attaches or replaces the scheduled tasks service during initialization.
func (s *Service) SetSchedules(sc *appschedules.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.schedules = sc
		return nil
	})
}

// Automations returns the CON-20 event-driven automations service if configured.
func (s *Service) Automations() *appautomations.Service {
	var a *appautomations.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		a = s.automations
		return nil
	})
	return a
}

// SetAutomations attaches or replaces the event-driven automations service during initialization.
func (s *Service) SetAutomations(a *appautomations.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.automations = a
		return nil
	})
}

// Remote returns the optional CON-22 Tailscale remote access service if configured.
func (s *Service) Remote() *appremote.Service {
	var r *appremote.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		r = s.remote
		return nil
	})
	return r
}

// SetRemote attaches or replaces the optional Tailscale remote service during initialization.
func (s *Service) SetRemote(r *appremote.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.remote = r
		return nil
	})
}

// Watchers returns the CON-31 one-shot agent watchers service if configured.
func (s *Service) Watchers() *appwatchers.Service {
	var w *appwatchers.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		w = s.watchers
		return nil
	})
	return w
}

// SetWatchers attaches or replaces the agent watchers service during initialization.
func (s *Service) SetWatchers(w *appwatchers.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.watchers = w
		return nil
	})
}

// Updates returns the service that checks for new versions of Conduit if configured.
func (s *Service) Updates() *appupdates.Service {
	var u *appupdates.Service
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		u = s.updates
		return nil
	})
	return u
}

// SetUpdates attaches or replaces the update service during initialization.
func (s *Service) SetUpdates(u *appupdates.Service) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.updates = u
		return nil
	})
}

// RuntimeInfo returns a copy of the instance identity, auth token, and endpoints.
func (s *Service) RuntimeInfo() domain.RuntimeInfo {
	var info domain.RuntimeInfo
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		info = s.info
		return nil
	})
	return info
}

// State returns the current lifecycle state of the daemon.
func (s *Service) State() domain.State {
	var st domain.State
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		st = s.state
		return nil
	})
	return st
}

// Health builds the current health read model.
func (s *Service) Health() HealthStatus {
	var st domain.State
	var info domain.RuntimeInfo
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		st = s.state
		info = s.info
		return nil
	})
	head, _ := s.bus.SnapshotWindow()
	var uptime int64
	if !info.StartedAt.IsZero() {
		uptime = s.now().Sub(info.StartedAt).Milliseconds()
		if uptime < 0 {
			uptime = 0
		}
	}
	return HealthStatus{
		InstanceID:     info.InstanceID,
		PID:            info.PID,
		State:          st,
		Version:        buildinfo.Version(),
		HeadCursor:     head,
		ActivePTYCount: s.ActivePTYCount(),
		StartedAt:      info.StartedAt,
		UptimeMS:       uptime,
	}
}

// ActivePTYCount is the number of terminals that run now.
func (s *Service) ActivePTYCount() int {
	count := 0
	if termSvc := s.Terminals(); termSvc != nil {
		for _, ts := range termSvc.ListTerminals(context.Background(), appterminal.ListFilter{}) {
			if ts.Status == domainterminal.StatusRunning {
				count++
			}
		}
	}
	return count
}

// RegisterCloser records an owned resource (such as a storage handle) to close
// during bounded daemon shutdown.
func (s *Service) RegisterCloser(closer io.Closer) {
	if closer == nil {
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.closers = append(s.closers, closer)
		return nil
	})
}

// Start acquires the single-writer lock, prepares stale socket cleanup, binds
// the transport listeners, publishes daemon.json, and enters StateRunning.
func (s *Service) Start(ctx context.Context, transport Transport) (domain.RuntimeInfo, error) {
	if transport == nil {
		return domain.RuntimeInfo{}, errors.New("daemon transport is required")
	}
	if err := ctx.Err(); err != nil {
		return domain.RuntimeInfo{}, err
	}
	if st := s.State(); st != domain.StateStarting {
		return domain.RuntimeInfo{}, fmt.Errorf("%w: daemon is in state %s", domain.ErrInvalidTransition, st)
	}

	lockHandle, err := s.locker.Acquire(ctx)
	if err != nil {
		s.runCancel()
		return domain.RuntimeInfo{}, err
	}

	if s.onLockAcquired != nil {
		if err := s.onLockAcquired(ctx); err != nil {
			s.runCancel()
			return domain.RuntimeInfo{}, errors.Join(err, lockHandle.Release())
		}
	}

	sockPath, err := lockHandle.PrepareUnixSocket(ctx)
	if err != nil {
		s.runCancel()
		return domain.RuntimeInfo{}, errors.Join(err, lockHandle.Release())
	}

	endpoints, err := transport.Start(ctx, sockPath, s.listenAddr)
	if err != nil {
		s.runCancel()
		return domain.RuntimeInfo{}, errors.Join(fmt.Errorf("start daemon transport: %w", err), lockHandle.Release())
	}

	startedAt := s.now()
	var info domain.RuntimeInfo
	err = lockscope.WithMutexLock(&s.mu, func() error {
		decision := rules.DecideLifecycleTransition(string(s.state), string(domain.StateRunning))
		if decision.Kind != rules.TransitionAllowed {
			return fmt.Errorf("%w: %s", domain.ErrInvalidTransition, decision.Reason)
		}
		s.info.StartedAt = startedAt
		s.info.UnixSocket = endpoints.UnixSocket
		s.info.HTTPURL = endpoints.HTTPURL
		info = s.info
		s.lockHandle = lockHandle
		s.transport = transport
		s.state = domain.StateRunning
		return nil
	})
	if err != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.shutdownTimeout)
		defer cancel()
		return domain.RuntimeInfo{}, errors.Join(err, transport.Shutdown(shutdownCtx), lockHandle.Release())
	}

	if err := lockHandle.PublishDescriptor(ctx, info); err != nil {
		report := s.Shutdown(context.Background())
		return domain.RuntimeInfo{}, errors.Join(err, report.Err)
	}
	return info, nil
}

// StartStartup launches startup.Initialize bound to the daemon's run context.
func (s *Service) StartStartup() (StartupState, error) {
	if s.State() != domain.StateRunning {
		return StartupState{}, domain.ErrDraining
	}
	return s.startup.Start(s.runCtx)
}

// ReadCatalog delegates to projects.Service.ReadCatalog.
func (s *Service) ReadCatalog(ctx context.Context) (projects.Catalog, error) {
	if s.projects == nil {
		return projects.Catalog{}, ErrProjectsUnavailable
	}
	return s.projects.ReadCatalog(ctx)
}

type namedProjectRegistrar interface {
	RegisterLocalProjectWithName(context.Context, string, string, string) (projects.RegistrationOutcome, error)
}

type projectUnregistrar interface {
	UnregisterProject(context.Context, projectdomain.ID) (bool, error)
}

// UnregisterProject removes a project from the local catalog and emits projects.updated.
func (s *Service) UnregisterProject(ctx context.Context, projectID projectdomain.ID) (bool, error) {
	if s.State() != domain.StateRunning {
		return false, domain.ErrDraining
	}
	if s.projects == nil {
		return false, ErrProjectsUnavailable
	}
	unreg, ok := s.projects.(projectUnregistrar)
	if !ok {
		return false, errors.New("project catalog does not support unregistering projects")
	}
	deleted, err := unreg.UnregisterProject(ctx, projectID)
	if err == nil && deleted {
		_, _ = s.bus.Publish(domain.KindProjectsUpdated, map[string]any{
			"action":     "unregistered",
			"project_id": projectID,
		})
	}
	return deleted, err
}

// RegisterLocalProject registers a project and emits projects.updated on persistence.
func (s *Service) RegisterLocalProject(ctx context.Context, input, base string) (projects.RegistrationOutcome, error) {
	return s.RegisterLocalProjectWithName(ctx, input, base, "")
}

// RegisterLocalProjectWithName registers a project with an optional custom display name.
func (s *Service) RegisterLocalProjectWithName(ctx context.Context, input, base, displayName string) (projects.RegistrationOutcome, error) {
	if s.State() != domain.StateRunning {
		return projects.RegistrationOutcome{}, domain.ErrDraining
	}
	if s.projects == nil {
		return projects.RegistrationOutcome{}, ErrProjectsUnavailable
	}
	var (
		outcome projects.RegistrationOutcome
		err     error
	)
	if named, ok := s.projects.(namedProjectRegistrar); ok {
		outcome, err = named.RegisterLocalProjectWithName(ctx, input, base, displayName)
	} else {
		outcome, err = s.projects.RegisterLocalProject(ctx, input, base)
	}
	if outcome.Persisted && outcome.Kind == projectdomain.RegistrationAllowed {
		_, _ = s.bus.Publish(domain.KindProjectsUpdated, map[string]any{
			"action":     "registered",
			"project_id": outcome.Project.ID,
			"name":       outcome.Project.Name,
		})
	}
	return outcome, err
}

// RestoreLastProject delegates to projects.Service.RestoreLastProject.
func (s *Service) RestoreLastProject(ctx context.Context, appID projectdomain.ApplicationID) (projects.RestoreOutcome, error) {
	if s.projects == nil {
		return projects.RestoreOutcome{}, ErrProjectsUnavailable
	}
	return s.projects.RestoreLastProject(ctx, appID)
}

// RecordOpenedProject records the last-opened project and emits projects.updated on persistence.
func (s *Service) RecordOpenedProject(ctx context.Context, appID projectdomain.ApplicationID, projectID projectdomain.ID) (projects.OpenedOutcome, error) {
	if s.State() != domain.StateRunning {
		return projects.OpenedOutcome{}, domain.ErrDraining
	}
	if s.projects == nil {
		return projects.OpenedOutcome{}, ErrProjectsUnavailable
	}
	outcome, err := s.projects.RecordOpenedProject(ctx, appID, projectID)
	if outcome.Persisted {
		_, _ = s.bus.Publish(domain.KindProjectsUpdated, map[string]any{
			"action":      "opened",
			"application": appID,
			"project_id":  outcome.Project.ID,
		})
	}
	return outcome, err
}

// Shutdown executes an idempotent, bounded graceful shutdown of listeners,
// event bus, active startup/process cleanups, owned closers, runtime files, and lock.
func (s *Service) Shutdown(ctx context.Context) domain.ShutdownReport {
	var alreadyShuttingDown bool
	var transport Transport
	var lockHandle LockHandle
	var closers []io.Closer
	var instanceID domain.InstanceID

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		decision := rules.DecideLifecycleTransition(string(s.state), string(domain.StateDraining))
		if decision.Kind == rules.TransitionIdempotent {
			alreadyShuttingDown = true
			return nil
		}
		s.state = domain.StateDraining
		transport = s.transport
		lockHandle = s.lockHandle
		instanceID = s.info.InstanceID
		closers = append([]io.Closer(nil), s.closers...)
		return nil
	})
	if alreadyShuttingDown {
		select {
		case <-s.shutdownDone:
			return s.latestReport()
		case <-ctx.Done():
			return domain.ShutdownReport{Complete: false, Err: ctx.Err()}
		}
	}

	shutdownCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		shutdownCtx, cancel = context.WithTimeout(ctx, s.shutdownTimeout)
		defer cancel()
	}

	s.runCancel()
	_, _ = s.bus.Publish(domain.KindDaemonShuttingDown, map[string]any{"instance_id": instanceID})
	s.bus.Close()

	// Cancel active background work (chat turns, schedules, watchers) BEFORE
	// draining HTTP so long-running turns never burn the entire shutdown budget.
	var chatDrainErr error
	if c := s.Chat(); c != nil {
		chatDrainErr = c.Shutdown(shutdownCtx)
	}

	var schedulesDrainErr error
	if sc := s.Schedules(); sc != nil {
		schedulesDrainErr = sc.Shutdown(shutdownCtx)
	}

	if ws := s.Watchers(); ws != nil {
		ws.Stop()
	}

	var assistantDrainErr error
	if a := s.Assistant(); a != nil {
		assistantDrainErr = a.Shutdown(shutdownCtx)
	}

	var httpErr error
	if transport != nil {
		httpErr = transport.Shutdown(shutdownCtx)
	}

	var mcpDrainErr error
	if s.mcp != nil {
		mcpDrainErr = s.mcp.Shutdown(shutdownCtx)
	}

	var terminalsDrainErr error
	if t := s.Terminals(); t != nil {
		terminalsDrainErr = t.Shutdown(shutdownCtx)
	}

	var lspDrainErr error
	if l := s.LSP(); l != nil {
		lspDrainErr = l.Shutdown(shutdownCtx)
	}

	var browserDrainErr error
	if b := s.Browser(); b != nil {
		browserDrainErr = b.Shutdown(shutdownCtx)
	}

	var pluginsDrainErr error
	if p := s.Plugins(); p != nil {
		pluginsDrainErr = p.Shutdown(shutdownCtx)
	}

	var remoteDrainErr error
	if rm := s.Remote(); rm != nil {
		remoteDrainErr = rm.Shutdown(shutdownCtx)
	}

	startupDrainErr := s.startup.Drain(shutdownCtx)
	pending, procCleanupErr := s.processes.ShutdownAll(shutdownCtx)
	cleanupErr := errors.Join(assistantDrainErr, chatDrainErr, mcpDrainErr, terminalsDrainErr, lspDrainErr, browserDrainErr, pluginsDrainErr, schedulesDrainErr, remoteDrainErr, startupDrainErr, procCleanupErr)

	// Run closers in LIFO order so dependents (e.g. sessionPool) close BEFORE
	// underlying resources (e.g. Turso DB store).
	var closerErrs []error
	for i := len(closers) - 1; i >= 0; i-- {
		if err := closers[i].Close(); err != nil {
			closerErrs = append(closerErrs, err)
		}
	}
	cleanupErr = errors.Join(cleanupErr, errors.Join(closerErrs...))

	var artifactErr, lockErr error
	if lockHandle != nil {
		artifactErr = lockHandle.CleanupArtifacts(shutdownCtx)
		lockErr = lockHandle.Release()
	}

	decision := rules.DecideShutdownOutcome(rules.ShutdownFacts{
		PendingProcesses: len(pending),
		HTTPDrainFailed:  httpErr != nil,
		CleanupFailed:    cleanupErr != nil,
		ArtifactFailed:   artifactErr != nil,
		LockFailed:       lockErr != nil,
	})
	report := domain.ShutdownReport{
		Complete:       decision.Kind == rules.ShutdownClean,
		Pending:        pending,
		HTTPDrainErr:   httpErr,
		CleanupErr:     cleanupErr,
		ArtifactErr:    artifactErr,
		LockReleaseErr: lockErr,
		Err:            errors.Join(httpErr, cleanupErr, artifactErr, lockErr),
	}
	if !report.Complete && report.Err == nil {
		report.Err = fmt.Errorf("%w: %s", domain.ErrShutdownIncomplete, decision.Reason)
	}

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.state = domain.StateStopped
		s.report = report
		close(s.shutdownDone)
		return nil
	})
	return report
}

// Done closes when the daemon has finished shutting down.
func (s *Service) Done() <-chan struct{} { return s.shutdownDone }

func (s *Service) latestReport() domain.ShutdownReport {
	var r domain.ShutdownReport
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		r = s.report
		r.Pending = append([]domain.PendingCleanup(nil), s.report.Pending...)
		return nil
	})
	return r
}

func generateAuthToken(source io.Reader) (string, error) {
	var raw [32]byte
	if _, err := io.ReadFull(source, raw[:]); err != nil {
		return "", fmt.Errorf("generate daemon auth token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
