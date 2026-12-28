package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/charmbracelet/x/ansi"
)

var wbStyles = struct {
	header      lipgloss.Style
	badgeLive   lipgloss.Style
	badgeWarn   lipgloss.Style
	badgeDanger lipgloss.Style
	badgeAccent lipgloss.Style
	panel       lipgloss.Style
	panelFocus  lipgloss.Style
	section     lipgloss.Style
	selected    lipgloss.Style
	muted       lipgloss.Style
	humanAuthor lipgloss.Style
	botAuthor   lipgloss.Style
	sysAuthor   lipgloss.Style
	footer      lipgloss.Style
	inputBox    lipgloss.Style
	inputFocus  lipgloss.Style
}{
	header:      lipgloss.NewStyle().Bold(true).Padding(0, 1),
	badgeLive:   lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Bold(true),
	badgeWarn:   lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true),
	badgeDanger: lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true),
	badgeAccent: lipgloss.NewStyle().Foreground(lipgloss.Color("141")).Bold(true),
	panel:       lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238")).Padding(0, 1),
	panelFocus:  lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("141")).Padding(0, 1),
	section:     lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Bold(true),
	selected:    lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("60")).Bold(true),
	muted:       lipgloss.NewStyle().Foreground(lipgloss.Color("245")),
	humanAuthor: lipgloss.NewStyle().Foreground(lipgloss.Color("81")).Bold(true),
	botAuthor:   lipgloss.NewStyle().Foreground(lipgloss.Color("141")).Bold(true),
	sysAuthor:   lipgloss.NewStyle().Foreground(lipgloss.Color("214")),
	footer:      lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Padding(0, 1),
	inputBox:    lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("238")).Padding(0, 1),
	inputFocus:  lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("141")).Padding(0, 1),
}

func (m *WorkbenchModel) View() tea.View {
	if m.showHelp {
		return m.renderHelpView()
	}

	header := m.renderHeader()
	footer := m.renderFooter()
	bodyHeight := max(6, m.height-lipgloss.Height(header)-lipgloss.Height(footer))

	var body string
	if m.width >= 96 {
		sideW := clampInt(m.width/4, 24, 32)
		inspW := clampInt(m.width/4, 28, 38)
		chatW := max(30, m.width-sideW-inspW)
		body = lipgloss.JoinHorizontal(
			lipgloss.Top,
			m.renderSidebarPane(sideW, bodyHeight),
			m.renderChatPane(chatW, bodyHeight),
			m.renderInspectorPane(inspW, bodyHeight),
		)
	} else {
		// Compact single-pane mode for narrow terminals.
		switch m.focus {
		case paneSidebar:
			body = m.renderSidebarPane(m.width, bodyHeight)
		case paneInspector:
			body = m.renderInspectorPane(m.width, bodyHeight)
		default:
			body = m.renderChatPane(m.width, bodyHeight)
		}
	}

	out := lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "")
	}
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

func (m *WorkbenchModel) renderHeader() string {
	connBadge := wbStyles.badgeWarn.Render(m.spinner.View() + " " + strings.ToUpper(string(m.wsState)))
	if m.wsState == wsStateConnected {
		connBadge = wbStyles.badgeLive.Render("● LIVE")
	} else if m.wsState == wsStateDisconnected {
		connBadge = wbStyles.badgeDanger.Render("○ OFFLINE")
	}

	parts := []string{
		wbStyles.badgeAccent.Render("CONDUIT"),
		connBadge,
		wbStyles.muted.Render(m.activeContextLabel()),
	}
	if m.globalPaused {
		parts = append(parts, wbStyles.badgeDanger.Render("[ALL BOTS PAUSED]"))
	} else if m.threadPaused {
		parts = append(parts, wbStyles.badgeWarn.Render("[THREAD PAUSED]"))
	}
	if len(m.approvals) > 0 {
		parts = append(parts, wbStyles.badgeWarn.Render(fmt.Sprintf("[! %d pending approvals]", len(m.approvals))))
	}
	if m.errorBanner != "" {
		parts = append(parts, wbStyles.badgeDanger.Render(m.errorBanner))
	} else if m.statusBanner != "" {
		parts = append(parts, wbStyles.muted.Render(m.statusBanner))
	}
	return wbStyles.header.Width(m.width).Render(strings.Join(parts, "  "))
}

func (m *WorkbenchModel) activeContextLabel() string {
	switch m.chatMode {
	case domainchat.ModeGlobalHome:
		return "Home DM @" + m.dmBotID
	case domainchat.ModeThreadDM:
		return fmt.Sprintf("Thread DM @%s (%s)", m.dmBotID, m.selectedThreadTitle())
	default:
		if m.selectedThreadID != "" {
			return fmt.Sprintf("%s / %s", m.selectedProjectName(), m.selectedThreadTitle())
		}
		if m.selectedProjectID != "" {
			return m.selectedProjectName()
		}
		return "No thread selected"
	}
}

func (m *WorkbenchModel) selectedProjectName() string {
	for _, p := range m.projects {
		if string(p.Project.ID) == m.selectedProjectID {
			return p.Project.Name
		}
	}
	return m.selectedProjectID
}

func (m *WorkbenchModel) selectedThreadTitle() string {
	for _, th := range m.threadsByProj[m.selectedProjectID] {
		if th.ID == m.selectedThreadID {
			return th.Title
		}
	}
	return m.selectedThreadID
}

func (m *WorkbenchModel) renderSidebarPane(w, h int) string {
	innerW := max(10, w-4)
	innerH := max(3, h-2)

	var lines []string
	lines = append(lines, wbStyles.section.Render("1 PROJECTS & BOTS"))

	if len(m.sidebarItems) == 0 {
		lines = append(lines, "", wbStyles.muted.Render("No projects or bots yet."))
	} else {
		shownBotHeader := false
		for i, item := range m.sidebarItems {
			if item.kind == sidebarBot && !shownBotHeader {
				shownBotHeader = true
				lines = append(lines, "", wbStyles.section.Render("BOTS (GLOBAL DM)"))
			}
			var raw string
			switch item.kind {
			case sidebarProject:
				raw = fmt.Sprintf("▸ %s (%s)", item.label, item.meta)
			case sidebarThread:
				marker := " "
				if item.projectID == m.selectedProjectID && item.threadID == m.selectedThreadID && m.chatMode != domainchat.ModeGlobalHome {
					marker = "•"
				}
				raw = fmt.Sprintf("  %s %s", marker, item.label)
			case sidebarBot:
				marker := " "
				if m.chatMode == domainchat.ModeGlobalHome && m.dmBotID == item.botID {
					marker = "•"
				}
				raw = fmt.Sprintf(" %s %s (%s)", marker, item.label, item.meta)
			}
			raw = ansi.Truncate(raw, innerW, "…")
			if i == m.sidebarIdx && m.focus == paneSidebar {
				lines = append(lines, wbStyles.selected.Width(innerW).Render(raw))
			} else if item.kind == sidebarProject {
				lines = append(lines, theme.title.Render(raw))
			} else {
				lines = append(lines, raw)
			}
		}
	}

	content := clipLines(lines, innerH)
	style := wbStyles.panel
	if m.focus == paneSidebar {
		style = wbStyles.panelFocus
	}
	return style.Width(w).Height(h).Render(content)
}

func (m *WorkbenchModel) renderChatPane(w, h int) string {
	innerW := max(16, w-4)
	inputH := 3
	msgAreaH := max(3, h-2-inputH-1)

	modeTag := "GROUP CHAT"
	if m.chatMode == domainchat.ModeThreadDM {
		modeTag = "THREAD DM @" + m.dmBotID
	} else if m.chatMode == domainchat.ModeGlobalHome {
		modeTag = "GLOBAL HOME @" + m.dmBotID
	}
	titleLine := wbStyles.section.Render("2 " + modeTag)

	var msgLines []string
	if len(m.messages) == 0 {
		msgLines = append(msgLines, wbStyles.muted.Render("No messages yet. Press 'i' to write a message (supports @mention)."))
	} else {
		for _, msg := range m.messages {
			author := msg.AuthorID
			authorStyle := wbStyles.sysAuthor
			switch msg.AuthorKind {
			case domainchat.AuthorHuman:
				author = "you"
				authorStyle = wbStyles.humanAuthor
			case domainchat.AuthorBot:
				author = "@" + strings.TrimPrefix(msg.AuthorID, "@")
				authorStyle = wbStyles.botAuthor
			}
			ts := ""
			if !msg.CreatedAt.IsZero() {
				ts = " " + wbStyles.muted.Render(msg.CreatedAt.Local().Format("15:04"))
			}
			msgLines = append(msgLines, authorStyle.Render(author)+ts)
			wrapped := ansi.Wrap(strings.TrimSpace(msg.Content), max(10, innerW-2), "")
			for _, wl := range strings.Split(wrapped, "\n") {
				msgLines = append(msgLines, "  "+wl)
			}
			msgLines = append(msgLines, "")
		}
	}

	// Scroll from bottom so newest messages are visible by default.
	total := len(msgLines)
	maxScroll := max(0, total-msgAreaH)
	scroll := min(m.chatScroll, maxScroll)
	end := max(0, total-scroll)
	start := max(0, end-msgAreaH)
	visibleMsgs := strings.Join(msgLines[start:end], "\n")

	promptPrefix := "> "
	placeholder := "Press 'i' to message (@coder, @reviewer, /help)…"
	if m.inputMode == inputNewThread {
		promptPrefix = "New thread title: "
		placeholder = "Type thread title and press Enter…"
	} else if m.sending {
		placeholder = m.spinner.View() + " Sending to daemon…"
	}
	inputText := wbStyles.muted.Render(placeholder)
	if m.inputMode != inputNone {
		inputText = promptPrefix + m.inputBuffer + "█"
	} else if m.inputBuffer != "" {
		inputText = promptPrefix + m.inputBuffer
	}
	inStyle := wbStyles.inputBox
	if m.inputMode != inputNone {
		inStyle = wbStyles.inputFocus
	}
	composer := inStyle.Width(innerW).Render(ansi.Truncate(inputText, max(8, innerW-2), "…"))

	body := lipgloss.JoinVertical(
		lipgloss.Left,
		titleLine,
		lipgloss.NewStyle().Height(msgAreaH).Render(visibleMsgs),
		composer,
	)

	style := wbStyles.panel
	if m.focus == paneChat || m.inputMode != inputNone {
		style = wbStyles.panelFocus
	}
	return style.Width(w).Height(h).Render(body)
}

func (m *WorkbenchModel) renderInspectorPane(w, h int) string {
	innerW := max(14, w-4)
	innerH := max(3, h-2)

	tabLabels := []string{
		fmt.Sprintf("Approvals(%d)", len(m.approvals)),
		fmt.Sprintf("TODOs(%d)", len(m.todos)),
		"Status",
	}
	var tabParts []string
	for i, lbl := range tabLabels {
		if inspectorTab(i) == m.inspectorTab {
			tabParts = append(tabParts, wbStyles.badgeAccent.Render("["+lbl+"]"))
		} else {
			tabParts = append(tabParts, wbStyles.muted.Render(lbl))
		}
	}
	lines := []string{wbStyles.section.Render("3 ") + strings.Join(tabParts, " "), ""}

	switch m.inspectorTab {
	case tabApprovals:
		if len(m.approvals) == 0 {
			lines = append(lines, wbStyles.muted.Render("No pending approval cards."))
		} else {
			for i, card := range m.approvals {
				head := fmt.Sprintf("[%s] @%s", approvalToolLabel(string(card.ToolName)), card.BotID)
				head = ansi.Truncate(head, innerW, "…")
				if i == m.approvalIdx {
					lines = append(lines, wbStyles.selected.Width(innerW).Render("▸ "+head))
				} else {
					lines = append(lines, "  "+wbStyles.badgeWarn.Render(head))
				}
				summary := ansi.Wrap(card.Summary, max(10, innerW-2), "")
				for _, sl := range strings.Split(summary, "\n") {
					lines = append(lines, "  "+sl)
				}
				if i == m.approvalIdx {
					lines = append(lines, "  "+wbStyles.badgeLive.Render("[y] Approve")+"  "+wbStyles.badgeDanger.Render("[x] Dismiss"))
				}
				lines = append(lines, "")
			}
		}

	case tabTodos:
		if len(m.todos) == 0 {
			lines = append(lines, wbStyles.muted.Render("No TODO items for this thread."))
		} else {
			for _, td := range m.todos {
				mark := "[ ]"
				switch td.Status {
				case projectstate.TodoDone:
					mark = "[x]"
				case projectstate.TodoInProgress:
					mark = "[~]"
				case projectstate.TodoBlocked:
					mark = "[!]"
				}
				owner := ""
				if td.OwnerBotID != "" {
					owner = " @" + td.OwnerBotID
				}
				lines = append(lines, ansi.Truncate(fmt.Sprintf("%s %s%s", mark, td.Title, owner), innerW, "…"))
			}
		}
		if len(m.handovers) > 0 {
			lines = append(lines, "", wbStyles.section.Render("LATEST HANDOVER"))
			latest := m.handovers[0]
			if latest.Summary != "" {
				for _, l := range strings.Split(ansi.Wrap(latest.Summary, innerW, ""), "\n") {
					lines = append(lines, l)
				}
			}
			if latest.NextStep != "" {
				lines = append(lines, wbStyles.muted.Render("Next: "+ansi.Truncate(latest.NextStep, max(8, innerW-6), "…")))
			}
		}

	case tabStatus:
		lines = append(lines, wbStyles.section.Render("DAEMON"))
		lines = append(lines, fmt.Sprintf("State: %s (pid %d)", m.health.State, m.health.PID))
		lines = append(lines, fmt.Sprintf("Cursor: %d  Last: %s", m.lastCursor, m.lastEventKind))
		lines = append(lines, "", wbStyles.section.Render("WORKTREES"))
		if len(m.worktrees) == 0 {
			lines = append(lines, wbStyles.muted.Render("None"))
		} else {
			for _, wt := range m.worktrees {
				dirty := "clean"
				if wt.Worktree.Dirty {
					dirty = "dirty"
				}
				lines = append(lines, ansi.Truncate(fmt.Sprintf("• %s (%s, %s)", wt.Worktree.BranchName, wt.Worktree.Role, dirty), innerW, "…"))
			}
		}
		lines = append(lines, "", wbStyles.section.Render("PULL REQUESTS"))
		if len(m.pullRequests) == 0 {
			lines = append(lines, wbStyles.muted.Render("None cached"))
		} else {
			for _, pr := range m.pullRequests {
				lines = append(lines, ansi.Truncate(fmt.Sprintf("#%s %s [%s/%s]", pr.ExternalID, pr.Title, pr.State, pr.CIStatus), innerW, "…"))
			}
		}
		lines = append(lines, "", wbStyles.section.Render(fmt.Sprintf("UNREAD NOTIFS (%d)", len(m.notifications))))
		for _, n := range m.notifications {
			lines = append(lines, ansi.Truncate("• "+n.Title, innerW, "…"))
		}
	}

	style := wbStyles.panel
	if m.focus == paneInspector {
		style = wbStyles.panelFocus
	}
	return style.Width(w).Height(h).Render(clipLines(lines, innerH))
}

func (m *WorkbenchModel) renderFooter() string {
	hints := "1/2/3 panes · Tab cycle · i chat (@mention + Tab) · d DM · n new thread · y/x approve/dismiss · p/P pause thread/all · a/t/s inspector · r sync · ? help · q quit"
	if m.inputMode == inputChat {
		hints = "CHAT INPUT: Enter send · Tab autocomplete @bot · Esc cancel"
	} else if m.inputMode == inputNewThread {
		hints = "NEW THREAD: Enter create · Esc cancel"
	}
	return wbStyles.footer.Width(m.width).Render(ansi.Truncate(hints, max(10, m.width-2), "…"))
}

func (m *WorkbenchModel) renderHelpView() tea.View {
	helpText := strings.Join([]string{
		wbStyles.badgeAccent.Render("Conduit Lightweight TUI — Keyboard Shortcuts"),
		"",
		"  1 / 2 / 3 / Tab    Switch focus (Sidebar / Chat / Inspector)",
		"  j / k / ↑ / ↓      Navigate list or scroll chat",
		"  Enter              Select project/thread/bot or focus chat composer",
		"  i                  Compose message (@mention + Tab autocomplete)",
		"  d                  Toggle Thread Private DM with bots / Group Chat",
		"  n                  Create a new thread in the selected project",
		"  a / t / s / [ / ]  Switch Inspector tab (Approvals / TODOs / Status)",
		"  y / x              Approve / Dismiss selected pending approval card",
		"  p                  Pause / Resume bots in active thread",
		"  P (Shift+p)        Pause / Resume ALL bots globally",
		"  r                  Manual HTTP resync from daemon",
		"  ? / Esc            Close this help screen",
		"  q / Ctrl+C         Quit TUI (daemon keeps running in background)",
	}, "\n")
	box := wbStyles.panelFocus.Width(min(78, m.width-4)).Render(helpText)
	centered := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
	v := tea.NewView(centered)
	v.AltScreen = true
	return v
}

func clipLines(lines []string, maxLines int) string {
	if len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:maxLines], "\n")
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// approvalToolLabel names a harness's own request the way the desktop app
// does; other cards show the Conduit tool.
func approvalToolLabel(toolName string) string {
	if toolName == string(domainapprovals.ToolHarnessPermission) {
		return "permission"
	}
	return toolName
}
