package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

type focusPane int

const (
	paneSidebar focusPane = iota
	paneChat
	paneInspector
)

type inspectorTab int

const (
	tabApprovals inspectorTab = iota
	tabTodos
	tabStatus
)

type sidebarItemKind int

const (
	sidebarProject sidebarItemKind = iota
	sidebarThread
	sidebarBot
)

type sidebarItem struct {
	kind      sidebarItemKind
	projectID string
	threadID  string
	botID     string
	label     string
	meta      string
}

type inputPurpose int

const (
	inputNone inputPurpose = iota
	inputChat
	inputNewThread
)

// Async Bubble Tea messages for daemon HTTP responses.
type bootstrapLoadedMsg struct {
	health        domaindaemon.HealthStatus
	projects      []domaindaemon.CatalogEntryDTO
	bots          []domainbots.EffectiveBotProfile
	threadsByProj map[string][]domainthreads.Thread
	approvals     []domainapprovals.ApprovalCard
	notifications []domainapprovals.Notification
	err           error
}

type threadsLoadedMsg struct {
	projectID string
	threads   []domainthreads.Thread
	err       error
}

type conversationLoadedMsg struct {
	conversation domainchat.Conversation
	messages     []domainchat.Message
	settings     *domainchat.ThreadSettings
	err          error
}

type inspectorLoadedMsg struct {
	projectID     string
	threadID      string
	todos         []projectstate.Todo
	handovers     []projectstate.Handover
	worktrees     []domainthreads.WorktreeView
	pullRequests  []projectstate.PullRequestCache
	verifications []projectstate.VerificationRun
	err           error
}

type approvalsLoadedMsg struct {
	approvals     []domainapprovals.ApprovalCard
	notifications []domainapprovals.Notification
	err           error
}

type messageSentMsg struct {
	result appchat.SendMessageResult
	err    error
}

type approvalResolvedMsg struct {
	action string
	result appapprovals.ResolveResult
	err    error
}

type pauseToggledMsg struct {
	global bool
	paused bool
	err    error
}

type threadCreatedMsg struct {
	detail appthreads.ThreadDetail
	err    error
}

// WorkbenchModel is Conduit's lightweight Bubble Tea v2 terminal client wired
// strictly over WorkbenchBackend (Go daemon HTTP + WebSocket API).
type WorkbenchModel struct {
	ctx     context.Context
	cancel  context.CancelFunc
	backend WorkbenchBackend

	width  int
	height int

	focus        focusPane
	inspectorTab inspectorTab
	showHelp     bool

	// Daemon connection & live WS stream state.
	health         domaindaemon.HealthStatus
	wsState        wsState
	stream         EventStreamPort
	lastCursor     uint64
	instanceID     domaindaemon.InstanceID
	reconnectDelay time.Duration
	lastEventKind  string
	spinner        spinner.Model
	spinning       bool // a spinner tick is scheduled

	// Read models hydrated exclusively from the daemon.
	projects      []domaindaemon.CatalogEntryDTO
	threadsByProj map[string][]domainthreads.Thread
	bots          []domainbots.EffectiveBotProfile
	sidebarItems  []sidebarItem
	sidebarIdx    int

	selectedProjectID string
	selectedThreadID  string
	chatMode          domainchat.ConversationMode
	dmBotID           string
	conversation      *domainchat.Conversation
	messages          []domainchat.Message
	chatScroll        int

	threadPaused bool
	globalPaused bool

	approvals     []domainapprovals.ApprovalCard
	approvalIdx   int
	notifications []domainapprovals.Notification
	todos         []projectstate.Todo
	handovers     []projectstate.Handover
	worktrees     []domainthreads.WorktreeView
	pullRequests  []projectstate.PullRequestCache
	verifications []projectstate.VerificationRun

	// Input composer state.
	inputMode    inputPurpose
	inputBuffer  string
	sending      bool
	statusBanner string
	errorBanner  string
}

// NewWorkbench constructs a thin Bubble Tea v2 client targeting backend.
func NewWorkbench(parentCtx context.Context, backend WorkbenchBackend) *WorkbenchModel {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	sp := spinner.New(spinner.WithSpinner(spinner.Dot))
	return &WorkbenchModel{
		ctx:            ctx,
		cancel:         cancel,
		backend:        backend,
		width:          120,
		height:         36,
		focus:          paneSidebar,
		inspectorTab:   tabApprovals,
		wsState:        wsStateConnecting,
		reconnectDelay: 500 * time.Millisecond,
		spinner:        sp,
		threadsByProj:  make(map[string][]domainthreads.Thread),
		chatMode:       domainchat.ModeGroup,
	}
}

// Close cancels background contexts and closes the active WebSocket stream.
func (m *WorkbenchModel) Close() {
	if m.stream != nil {
		_ = m.stream.Close()
		m.stream = nil
	}
	if m.cancel != nil {
		m.cancel()
	}
}

// Init hydrates the initial daemon snapshot and opens the live WS event stream.
func (m *WorkbenchModel) Init() tea.Cmd {
	return tea.Batch(
		m.startSpinner(),
		m.loadBootstrapCmd(),
		connectEventStreamCmd(m.ctx, m.backend, m.lastCursor, m.instanceID),
	)
}

// spinnerVisible reports whether the header or the chat input shows a spinner.
func (m *WorkbenchModel) spinnerVisible() bool {
	return m.sending || m.wsState == wsStateConnecting || m.wsState == wsStateReconnecting
}

// startSpinner resumes the tick loop unless it is already running.
func (m *WorkbenchModel) startSpinner() tea.Cmd {
	if m.spinning {
		return nil
	}
	m.spinning = true
	return m.spinner.Tick
}

func (m *WorkbenchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(40, msg.Width)
		m.height = max(12, msg.Height)
		return m, nil

	case spinner.TickMsg:
		// Every tick redraws the whole screen, so stop when no spinner is shown.
		if !m.spinnerVisible() {
			m.spinning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case bootstrapLoadedMsg:
		if msg.err != nil {
			m.errorBanner = "Daemon sync failed: " + msg.err.Error()
			return m, nil
		}
		m.errorBanner = ""
		m.health = msg.health
		m.projects = msg.projects
		m.bots = msg.bots
		if msg.threadsByProj != nil {
			m.threadsByProj = msg.threadsByProj
		}
		m.approvals = msg.approvals
		m.notifications = msg.notifications
		m.clampApprovalIdx()
		m.rebuildSidebar()

		// Auto-select first project/thread (or first bot) if nothing is selected yet.
		var cmds []tea.Cmd
		if m.selectedProjectID == "" && m.selectedThreadID == "" && m.dmBotID == "" {
			if cmd := m.selectDefaultSidebarItem(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		} else {
			cmds = append(cmds, m.reloadActiveConversationCmd(), m.reloadInspectorCmd())
		}
		return m, tea.Batch(cmds...)

	case threadsLoadedMsg:
		if msg.err != nil {
			m.errorBanner = "Load threads failed: " + msg.err.Error()
			return m, nil
		}
		m.threadsByProj[msg.projectID] = msg.threads
		m.rebuildSidebar()
		return m, nil

	case conversationLoadedMsg:
		if msg.err != nil {
			m.errorBanner = "Chat load failed: " + msg.err.Error()
			return m, nil
		}
		m.errorBanner = ""
		conv := msg.conversation
		m.conversation = &conv
		m.messages = msg.messages
		m.chatScroll = 0
		if msg.settings != nil {
			m.threadPaused = msg.settings.Paused
		}
		return m, nil

	case inspectorLoadedMsg:
		if msg.err != nil {
			// Non-fatal: inspector panels may not be populated for brand-new threads.
			return m, nil
		}
		if msg.projectID == m.selectedProjectID && msg.threadID == m.selectedThreadID {
			m.todos = msg.todos
			m.handovers = msg.handovers
			m.worktrees = msg.worktrees
			m.pullRequests = msg.pullRequests
			m.verifications = msg.verifications
		}
		return m, nil

	case approvalsLoadedMsg:
		if msg.err != nil {
			return m, nil
		}
		m.approvals = msg.approvals
		m.notifications = msg.notifications
		m.clampApprovalIdx()
		return m, nil

	case messageSentMsg:
		m.sending = false
		if msg.err != nil {
			m.errorBanner = "Send failed: " + msg.err.Error()
			return m, nil
		}
		m.errorBanner = ""
		m.statusBanner = fmt.Sprintf("Sent message (%d bot reply/replies)", len(msg.result.BotMessages))
		return m, m.reloadActiveConversationCmd()

	case approvalResolvedMsg:
		if msg.err != nil {
			m.errorBanner = fmt.Sprintf("Approval %s failed: %v", msg.action, msg.err)
			return m, nil
		}
		m.errorBanner = ""
		m.statusBanner = fmt.Sprintf("Approval %s: %s", msg.action, msg.result.Card.Status)
		return m, tea.Batch(m.loadApprovalsCmd(), m.reloadActiveConversationCmd())

	case pauseToggledMsg:
		if msg.err != nil {
			m.errorBanner = "Pause toggle failed: " + msg.err.Error()
			return m, nil
		}
		m.errorBanner = ""
		if msg.global {
			m.globalPaused = msg.paused
			if msg.paused {
				m.statusBanner = "All bots paused globally"
			} else {
				m.statusBanner = "Global bot pause cleared"
			}
		} else {
			m.threadPaused = msg.paused
			if msg.paused {
				m.statusBanner = "Thread bots paused"
			} else {
				m.statusBanner = "Thread bots resumed"
			}
		}
		return m, m.reloadActiveConversationCmd()

	case threadCreatedMsg:
		if msg.err != nil {
			m.errorBanner = "Create thread failed: " + msg.err.Error()
			return m, nil
		}
		m.errorBanner = ""
		th := msg.detail.Thread
		m.selectedProjectID = th.ProjectID
		m.selectedThreadID = th.ID
		m.chatMode = domainchat.ModeGroup
		m.dmBotID = ""
		m.statusBanner = "Created thread: " + th.Title
		return m, tea.Batch(
			m.loadThreadsCmd(th.ProjectID),
			m.reloadActiveConversationCmd(),
			m.reloadInspectorCmd(),
		)

	case wsConnectedMsg:
		m.stream = msg.stream
		m.wsState = wsStateConnected
		m.reconnectDelay = 500 * time.Millisecond
		return m, readNextEnvelopeCmd(m.ctx, m.stream)

	case wsEnvelopeMsg:
		env := msg.envelope
		if env.InstanceID != "" {
			m.instanceID = env.InstanceID
		}
		if env.Cursor > m.lastCursor {
			m.lastCursor = env.Cursor
		}
		m.lastEventKind = env.Kind

		plan := DecideEventRefresh(env.Kind)
		cmds := []tea.Cmd{readNextEnvelopeCmd(m.ctx, msg.stream)}
		if plan.FullResync {
			m.statusBanner = "Live stream resynced from daemon"
			cmds = append(cmds, m.loadBootstrapCmd())
		} else {
			if plan.ReloadCatalog {
				cmds = append(cmds, m.loadBootstrapCmd())
			}
			if plan.ReloadThreads && m.selectedProjectID != "" {
				cmds = append(cmds, m.loadThreadsCmd(m.selectedProjectID))
			}
			if plan.ReloadChat {
				cmds = append(cmds, m.reloadActiveConversationCmd())
			}
			if plan.ReloadApproval {
				cmds = append(cmds, m.loadApprovalsCmd())
			}
			if plan.ReloadTodos {
				cmds = append(cmds, m.reloadInspectorCmd())
			}
		}
		return m, tea.Batch(cmds...)

	case wsErrorMsg:
		if m.ctx.Err() != nil {
			m.wsState = wsStateDisconnected
			return m, nil
		}
		if m.stream != nil {
			_ = m.stream.Close()
			m.stream = nil
		}
		m.wsState = wsStateReconnecting
		delay := m.reconnectDelay
		m.reconnectDelay = min(5*time.Second, m.reconnectDelay*2)
		return m, tea.Batch(scheduleReconnectCmd(delay), m.startSpinner())

	case wsReconnectTickMsg:
		if m.ctx.Err() != nil {
			return m, nil
		}
		m.wsState = wsStateConnecting
		return m, tea.Batch(connectEventStreamCmd(m.ctx, m.backend, m.lastCursor, m.instanceID), m.startSpinner())

	case tea.KeyPressMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *WorkbenchModel) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		m.Close()
		return tea.Quit
	}

	if m.inputMode != inputNone {
		return m.handleInputKey(msg)
	}

	if m.showHelp {
		if k == "?" || k == "esc" || k == "q" {
			m.showHelp = false
		}
		return nil
	}

	switch k {
	case "q":
		m.Close()
		return tea.Quit
	case "?":
		m.showHelp = true
		return nil
	case "1":
		m.focus = paneSidebar
		return nil
	case "2":
		m.focus = paneChat
		return nil
	case "3":
		m.focus = paneInspector
		return nil
	case "tab":
		m.focus = (m.focus + 1) % 3
		return nil
	case "shift+tab":
		m.focus = (m.focus + 2) % 3
		return nil
	case "a":
		m.focus = paneInspector
		m.inspectorTab = tabApprovals
		return nil
	case "t":
		m.focus = paneInspector
		m.inspectorTab = tabTodos
		return nil
	case "s":
		m.focus = paneInspector
		m.inspectorTab = tabStatus
		return nil
	case "[":
		m.inspectorTab = (m.inspectorTab + 2) % 3
		return nil
	case "]":
		m.inspectorTab = (m.inspectorTab + 1) % 3
		return nil
	case "i":
		m.focus = paneChat
		m.inputMode = inputChat
		return nil
	case "n":
		if m.selectedProjectID == "" && len(m.projects) > 0 {
			m.selectedProjectID = string(m.projects[0].Project.ID)
		}
		if m.selectedProjectID != "" {
			m.inputMode = inputNewThread
			m.inputBuffer = ""
		} else {
			m.errorBanner = "Register a project before creating a thread"
		}
		return nil
	case "d":
		return m.cycleThreadDM()
	case "p":
		return m.toggleThreadPauseCmd()
	case "P":
		return m.toggleGlobalPauseCmd()
	case "r":
		m.statusBanner = "Refreshing from daemon..."
		return tea.Batch(m.loadBootstrapCmd(), m.reloadActiveConversationCmd(), m.reloadInspectorCmd())
	case "y":
		return m.resolveSelectedApprovalCmd(true)
	case "x":
		return m.resolveSelectedApprovalCmd(false)
	case "j", "down":
		return m.moveDown()
	case "k", "up":
		return m.moveUp()
	case "enter":
		return m.activateFocused()
	}
	return nil
}

func (m *WorkbenchModel) handleInputKey(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	switch k {
	case "esc":
		m.inputMode = inputNone
		m.inputBuffer = ""
		return nil
	case "enter":
		text := strings.TrimSpace(m.inputBuffer)
		purpose := m.inputMode
		m.inputMode = inputNone
		m.inputBuffer = ""
		if text == "" {
			return nil
		}
		if purpose == inputNewThread {
			return m.createThreadCmd(m.selectedProjectID, text)
		}
		return m.sendMessageCmd(text)
	case "tab":
		if m.inputMode == inputChat {
			m.autocompleteMention()
		}
		return nil
	case "backspace":
		if len(m.inputBuffer) > 0 {
			runes := []rune(m.inputBuffer)
			m.inputBuffer = string(runes[:len(runes)-1])
		}
		return nil
	case "space":
		m.inputBuffer += " "
		return nil
	default:
		if msg.Text != "" {
			m.inputBuffer += msg.Text
		} else if len([]rune(k)) == 1 {
			m.inputBuffer += k
		}
		return nil
	}
}

func (m *WorkbenchModel) autocompleteMention() {
	if len(m.bots) == 0 {
		return
	}
	idx := strings.LastIndex(m.inputBuffer, "@")
	if idx < 0 {
		// Append first bot mention as a shortcut when input has no @ yet.
		if m.inputBuffer != "" && !strings.HasSuffix(m.inputBuffer, " ") {
			m.inputBuffer += " "
		}
		m.inputBuffer += "@" + string(m.bots[0].ID) + " "
		return
	}
	prefix := strings.ToLower(strings.TrimSpace(m.inputBuffer[idx+1:]))
	for _, b := range m.bots {
		id := string(b.ID)
		if prefix == "" || strings.HasPrefix(strings.ToLower(id), prefix) {
			m.inputBuffer = m.inputBuffer[:idx] + "@" + id + " "
			return
		}
	}
}

func (m *WorkbenchModel) moveDown() tea.Cmd {
	switch m.focus {
	case paneSidebar:
		if len(m.sidebarItems) > 0 && m.sidebarIdx < len(m.sidebarItems)-1 {
			m.sidebarIdx++
		}
	case paneChat:
		m.chatScroll = max(0, m.chatScroll-1)
	case paneInspector:
		if m.inspectorTab == tabApprovals && len(m.approvals) > 0 && m.approvalIdx < len(m.approvals)-1 {
			m.approvalIdx++
		}
	}
	return nil
}

func (m *WorkbenchModel) moveUp() tea.Cmd {
	switch m.focus {
	case paneSidebar:
		if m.sidebarIdx > 0 {
			m.sidebarIdx--
		}
	case paneChat:
		m.chatScroll++
	case paneInspector:
		if m.inspectorTab == tabApprovals && m.approvalIdx > 0 {
			m.approvalIdx--
		}
	}
	return nil
}

func (m *WorkbenchModel) activateFocused() tea.Cmd {
	switch m.focus {
	case paneSidebar:
		if m.sidebarIdx < 0 || m.sidebarIdx >= len(m.sidebarItems) {
			return nil
		}
		item := m.sidebarItems[m.sidebarIdx]
		return m.selectSidebarItem(item)
	case paneChat:
		m.inputMode = inputChat
		return nil
	case paneInspector:
		if m.inspectorTab == tabApprovals {
			return m.resolveSelectedApprovalCmd(true)
		}
	}
	return nil
}

func (m *WorkbenchModel) selectSidebarItem(item sidebarItem) tea.Cmd {
	switch item.kind {
	case sidebarProject:
		m.selectedProjectID = item.projectID
		threads := m.threadsByProj[item.projectID]
		if len(threads) > 0 {
			m.selectedThreadID = threads[0].ID
			m.chatMode = domainchat.ModeGroup
			m.dmBotID = ""
			return tea.Batch(m.reloadActiveConversationCmd(), m.reloadInspectorCmd())
		}
		m.selectedThreadID = ""
		return m.loadThreadsCmd(item.projectID)
	case sidebarThread:
		m.selectedProjectID = item.projectID
		m.selectedThreadID = item.threadID
		m.chatMode = domainchat.ModeGroup
		m.dmBotID = ""
		return tea.Batch(m.reloadActiveConversationCmd(), m.reloadInspectorCmd())
	case sidebarBot:
		m.chatMode = domainchat.ModeGlobalHome
		m.dmBotID = item.botID
		return m.reloadActiveConversationCmd()
	}
	return nil
}

func (m *WorkbenchModel) cycleThreadDM() tea.Cmd {
	if m.selectedProjectID == "" || m.selectedThreadID == "" || len(m.bots) == 0 {
		return nil
	}
	if m.chatMode != domainchat.ModeThreadDM {
		m.chatMode = domainchat.ModeThreadDM
		m.dmBotID = string(m.bots[0].ID)
		m.statusBanner = "Switched to Thread DM with @" + m.dmBotID
		return m.reloadActiveConversationCmd()
	}
	// Advance to next bot, or cycle back to Group Chat after the last bot.
	for i, b := range m.bots {
		if string(b.ID) == m.dmBotID {
			if i+1 < len(m.bots) {
				m.dmBotID = string(m.bots[i+1].ID)
				m.statusBanner = "Switched to Thread DM with @" + m.dmBotID
			} else {
				m.chatMode = domainchat.ModeGroup
				m.dmBotID = ""
				m.statusBanner = "Switched back to Group Chat"
			}
			return m.reloadActiveConversationCmd()
		}
	}
	m.chatMode = domainchat.ModeGroup
	m.dmBotID = ""
	return m.reloadActiveConversationCmd()
}

func (m *WorkbenchModel) rebuildSidebar() {
	var items []sidebarItem
	for _, entry := range m.projects {
		pid := string(entry.Project.ID)
		threads := m.threadsByProj[pid]
		items = append(items, sidebarItem{
			kind:      sidebarProject,
			projectID: pid,
			label:     entry.Project.Name,
			meta:      fmt.Sprintf("%d", len(threads)),
		})
		for _, th := range threads {
			items = append(items, sidebarItem{
				kind:      sidebarThread,
				projectID: pid,
				threadID:  th.ID,
				label:     th.Title,
				meta:      string(th.Kind),
			})
		}
	}
	for _, bot := range m.bots {
		label := bot.Name
		if strings.TrimSpace(label) == "" {
			label = string(bot.ID)
		}
		items = append(items, sidebarItem{
			kind:  sidebarBot,
			botID: string(bot.ID),
			label: label,
			meta:  "@" + string(bot.ID),
		})
	}
	m.sidebarItems = items
	if m.sidebarIdx >= len(m.sidebarItems) {
		m.sidebarIdx = max(0, len(m.sidebarItems)-1)
	}
}

func (m *WorkbenchModel) selectDefaultSidebarItem() tea.Cmd {
	for i, item := range m.sidebarItems {
		if item.kind == sidebarThread {
			m.sidebarIdx = i
			return m.selectSidebarItem(item)
		}
	}
	for i, item := range m.sidebarItems {
		if item.kind == sidebarBot {
			m.sidebarIdx = i
			return m.selectSidebarItem(item)
		}
	}
	if len(m.sidebarItems) > 0 {
		m.sidebarIdx = 0
		return m.selectSidebarItem(m.sidebarItems[0])
	}
	return nil
}

func (m *WorkbenchModel) clampApprovalIdx() {
	if m.approvalIdx >= len(m.approvals) {
		m.approvalIdx = max(0, len(m.approvals)-1)
	}
}

func (m *WorkbenchModel) loadBootstrapCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
		defer cancel()

		health, err := m.backend.Health(ctx)
		if err != nil {
			return bootstrapLoadedMsg{err: err}
		}
		catalog, err := m.backend.ReadCatalog(ctx)
		if err != nil {
			return bootstrapLoadedMsg{err: err}
		}
		bots, _ := m.backend.ListBots(ctx, "", "")
		threadsByProj := make(map[string][]domainthreads.Thread, len(catalog.Entries))
		for _, entry := range catalog.Entries {
			pid := string(entry.Project.ID)
			if ths, terr := m.backend.ListThreads(ctx, domainthreads.ThreadFilter{
				ProjectID: pid,
				Status:    domainthreads.ThreadStatusActive,
				Limit:     50,
			}); terr == nil {
				threadsByProj[pid] = ths
			}
		}
		approvals, _ := m.backend.ListApprovals(ctx, domainapprovals.ApprovalFilter{
			Statuses: []domainapprovals.Status{domainapprovals.StatusPending},
			Limit:    50,
		})
		notifs, _ := m.backend.ListNotifications(ctx, domainapprovals.NotificationFilter{
			UnreadOnly: true,
			Limit:      25,
		})
		return bootstrapLoadedMsg{
			health:        health,
			projects:      catalog.Entries,
			bots:          bots,
			threadsByProj: threadsByProj,
			approvals:     approvals,
			notifications: notifs,
		}
	}
}

func (m *WorkbenchModel) loadThreadsCmd(projectID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 6*time.Second)
		defer cancel()
		ths, err := m.backend.ListThreads(ctx, domainthreads.ThreadFilter{
			ProjectID: projectID,
			Status:    domainthreads.ThreadStatusActive,
			Limit:     50,
		})
		return threadsLoadedMsg{projectID: projectID, threads: ths, err: err}
	}
}

func (m *WorkbenchModel) reloadActiveConversationCmd() tea.Cmd {
	mode := m.chatMode
	pid := m.selectedProjectID
	tid := m.selectedThreadID
	botID := m.dmBotID

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
		defer cancel()

		var (
			conv     domainchat.Conversation
			settings *domainchat.ThreadSettings
			err      error
		)
		switch mode {
		case domainchat.ModeGlobalHome:
			if botID == "" {
				return nil
			}
			conv, err = m.backend.OpenGlobalHomeChat(ctx, botID)
		case domainchat.ModeThreadDM:
			if pid == "" || tid == "" || botID == "" {
				return nil
			}
			conv, err = m.backend.OpenThreadDM(ctx, pid, tid, botID)
		default:
			if pid == "" || tid == "" {
				return nil
			}
			conv, err = m.backend.OpenGroupChat(ctx, pid, tid)
		}
		if err != nil {
			return conversationLoadedMsg{err: err}
		}
		msgs, err := m.backend.ListChatMessages(ctx, conv.ID, 0, 100)
		if err != nil {
			return conversationLoadedMsg{err: err}
		}
		if pid != "" && tid != "" {
			if st, serr := m.backend.GetThreadChatSettings(ctx, pid, tid); serr == nil {
				settings = &st
			}
		}
		return conversationLoadedMsg{
			conversation: conv,
			messages:     msgs,
			settings:     settings,
		}
	}
}

func (m *WorkbenchModel) reloadInspectorCmd() tea.Cmd {
	pid := m.selectedProjectID
	tid := m.selectedThreadID
	if pid == "" || tid == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 6*time.Second)
		defer cancel()
		todos, _ := m.backend.ListTodos(ctx, pid, tid)
		handovers, _ := m.backend.ListHandovers(ctx, pid, tid, 5)
		wts, _ := m.backend.ListWorktrees(ctx, pid, tid)
		prs, _ := m.backend.ListCachedPullRequests(ctx, pid, tid)
		vers, _ := m.backend.ListVerifications(ctx, pid, tid)
		return inspectorLoadedMsg{
			projectID:     pid,
			threadID:      tid,
			todos:         todos,
			handovers:     handovers,
			worktrees:     wts,
			pullRequests:  prs,
			verifications: vers,
		}
	}
}

func (m *WorkbenchModel) loadApprovalsCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 6*time.Second)
		defer cancel()
		approvals, err := m.backend.ListApprovals(ctx, domainapprovals.ApprovalFilter{
			Statuses: []domainapprovals.Status{domainapprovals.StatusPending},
			Limit:    50,
		})
		notifs, _ := m.backend.ListNotifications(ctx, domainapprovals.NotificationFilter{
			UnreadOnly: true,
			Limit:      25,
		})
		return approvalsLoadedMsg{approvals: approvals, notifications: notifs, err: err}
	}
}

func (m *WorkbenchModel) sendMessageCmd(content string) tea.Cmd {
	if m.conversation == nil {
		m.errorBanner = "Select a thread or bot before sending a message"
		return nil
	}
	convID := m.conversation.ID
	m.sending = true
	return tea.Batch(m.startSpinner(), func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 60*time.Second)
		defer cancel()
		res, err := m.backend.SendChatMessage(ctx, convID, appchat.SendMessageRequest{
			AuthorID: "human-tui",
			Content:  content,
		})
		return messageSentMsg{result: res, err: err}
	})
}

func (m *WorkbenchModel) resolveSelectedApprovalCmd(approve bool) tea.Cmd {
	if len(m.approvals) == 0 || m.approvalIdx < 0 || m.approvalIdx >= len(m.approvals) {
		m.statusBanner = "No pending approvals to resolve"
		return nil
	}
	card := m.approvals[m.approvalIdx]
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		defer cancel()
		if approve {
			res, err := m.backend.ApproveCard(ctx, appapprovals.ApproveRequest{
				ApprovalID:          card.ID,
				ActorID:             "human-tui",
				ExpectedBindingHash: card.BindingHash,
				ExpectedVersion:     card.Version,
			})
			return approvalResolvedMsg{action: "approved", result: res, err: err}
		}
		res, err := m.backend.DismissCard(ctx, appapprovals.DismissRequest{
			ApprovalID:          card.ID,
			ActorID:             "human-tui",
			Reason:              "Dismissed from Conduit TUI",
			ExpectedBindingHash: card.BindingHash,
			ExpectedVersion:     card.Version,
		})
		return approvalResolvedMsg{action: "dismissed", result: res, err: err}
	}
}

func (m *WorkbenchModel) toggleThreadPauseCmd() tea.Cmd {
	pid := m.selectedProjectID
	tid := m.selectedThreadID
	if pid == "" || tid == "" {
		m.errorBanner = "Select a thread to pause/resume bots"
		return nil
	}
	currentlyPaused := m.threadPaused
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
		defer cancel()
		if currentlyPaused {
			_, err := m.backend.ResumeThreadChat(ctx, pid, tid)
			return pauseToggledMsg{global: false, paused: false, err: err}
		}
		err := m.backend.PauseThreadChat(ctx, pid, tid, "Paused from Conduit TUI", false)
		return pauseToggledMsg{global: false, paused: true, err: err}
	}
}

func (m *WorkbenchModel) toggleGlobalPauseCmd() tea.Cmd {
	currentlyPaused := m.globalPaused
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
		defer cancel()
		if currentlyPaused {
			st, err := m.backend.ResumeGlobalChat(ctx)
			return pauseToggledMsg{global: true, paused: st.Paused, err: err}
		}
		st, err := m.backend.PauseGlobalChat(ctx, "Paused globally from Conduit TUI", false)
		return pauseToggledMsg{global: true, paused: st.Paused, err: err}
	}
}

func (m *WorkbenchModel) createThreadCmd(projectID, title string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		detail, err := m.backend.CreateThread(ctx, appthreads.CreateThreadRequest{
			ProjectID: projectID,
			Kind:      domainthreads.ThreadKindFree,
			Title:     title,
		})
		return threadCreatedMsg{detail: detail, err: err}
	}
}

// Read-only state accessors for diagnostics and tests.
func (m *WorkbenchModel) Connected() bool                        { return m.wsState == wsStateConnected }
func (m *WorkbenchModel) Messages() []domainchat.Message         { return m.messages }
func (m *WorkbenchModel) Approvals() []domainapprovals.ApprovalCard { return m.approvals }
func (m *WorkbenchModel) Todos() []projectstate.Todo             { return m.todos }
func (m *WorkbenchModel) ThreadPaused() bool                     { return m.threadPaused }
func (m *WorkbenchModel) GlobalPaused() bool                     { return m.globalPaused }
func (m *WorkbenchModel) ActiveConversation() *domainchat.Conversation { return m.conversation }
func (m *WorkbenchModel) LastCursor() uint64                     { return m.lastCursor }
