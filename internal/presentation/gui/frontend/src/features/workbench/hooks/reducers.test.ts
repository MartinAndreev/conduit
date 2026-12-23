import { describe, expect, it } from 'vitest';
import { initialWorkbenchNavState, workbenchNavReducer } from './useWorkbenchNavigation';
import { workbenchLayoutReducer } from './useWorkbenchLayout';
import { botSettingsFormReducer, createInitialBotSettingsState } from '@/features/bots';
import { automationsReducer, createInitialAutomationsState } from '@/features/automations';
import { tasksHubReducer } from '@/features/tasks';
import { skillsCatalogReducer } from '@/features/skills';
import { usagePopoverReducer, formatResetCountdown } from '@/features/usage';
import { DEFAULT_LOCAL_PREFS, settingsReducer } from '@/features/settings';
import { initialTerminalTabsUIState, terminalTabsReducer } from '@/features/terminal';
import { codeEditorReducer, initialCodeEditorState } from '@/features/editor';
import { mockBots } from '@/shared/test/mock-data';

describe('Workbench pure reducers', () => {
  it('handles workbench navigation transitions and resets file/diff paths on thread change', () => {
    let state = workbenchNavReducer(initialWorkbenchNavState, { type: 'select_file', path: 'README.md' });
    state = workbenchNavReducer(state, { type: 'select_file', path: 'cmd/conduit/main.go' });
    state = workbenchNavReducer(state, { type: 'select_file', path: 'README.md' });
    expect(state.openFileTabs).toEqual(['README.md', 'cmd/conduit/main.go']);
    expect(state.selectedFilePath).toBe('README.md');

    // Closing active tab selects adjacent tab
    state = workbenchNavReducer(state, { type: 'close_file_tab', path: 'README.md' });
    expect(state.openFileTabs).toEqual(['cmd/conduit/main.go']);
    expect(state.selectedFilePath).toBe('cmd/conduit/main.go');

    // Close other tabs keeps only target
    state = workbenchNavReducer(state, { type: 'select_file', path: 'go.mod' });
    state = workbenchNavReducer(state, { type: 'close_other_tabs', keepPath: 'go.mod' });
    expect(state.openFileTabs).toEqual(['go.mod']);

    state = workbenchNavReducer(state, {
      type: 'select_thread',
      projectId: 'proj_1',
      threadId: 'thr_1',
      worktreeId: 'wt_1',
    });
    expect(state.selectedFilePath).toBeUndefined();
    expect(state.openFileTabs).toEqual([]);
    expect(state.activeSelection).toEqual({
      kind: 'thread',
      projectId: 'proj_1',
      threadId: 'thr_1',
      worktreeId: 'wt_1',
    });

    state = workbenchNavReducer(state, { type: 'select_bot', botId: 'kyle', initialTab: 'settings' });
    expect(state.botSubTab).toBe('settings');
    expect(state.activeSelection).toEqual({ kind: 'bot', botId: 'kyle' });
  });

  it('auto-collapses inspector & sidebar on narrow viewport widths', () => {
    const initial = {
      sidebarOpen: true,
      inspectorOpen: true,
      centerTab: 'chat' as const,
      splitView: true,
      inspectorTab: 'files' as const,
      settingsSection: 'general' as const,
    };
    const narrow = workbenchLayoutReducer(initial, { type: 'apply_responsive_width', width: 700 });
    expect(narrow.inspectorOpen).toBe(false);
    expect(narrow.splitView).toBe(false);
    expect(narrow.sidebarOpen).toBe(false);
  });

  it('updates harness -> default model and toggles skills in botSettingsFormReducer', () => {
    const kyle = mockBots.find((b) => b.id === 'kyle') ?? mockBots[0];
    let state = createInitialBotSettingsState(kyle);
    state = botSettingsFormReducer(state, { type: 'set_harness', harness: 'codex' });
    expect(state.harness).toBe('codex');
    expect(state.model).toBe('gpt-5.3-codex');

    state = botSettingsFormReducer(state, { type: 'toggle_skill', skillId: 'go-ddd' });
    const hasSkill = state.selectedSkills.includes('go-ddd');
    state = botSettingsFormReducer(state, { type: 'toggle_skill', skillId: 'go-ddd' });
    expect(state.selectedSkills.includes('go-ddd')).toBe(!hasSkill);
  });

  it('cycles templates in automationsReducer and resets team filter on provider switch in tasksHubReducer', () => {
    const autoInitial = createInitialAutomationsState(true);
    const nextAuto = automationsReducer(autoInitial, { type: 'apply_next_template' });
    expect(nextAuto.templateIdx).toBe(1);
    expect(nextAuto.agent).toBe('codex');

    const tasksState = tasksHubReducer(
      {
        provider: 'linear',
        subTab: 'issues',
        viewMode: 'list',
        teamFilter: 'Conduit',
        statusFilter: 'all',
        search: '',
      },
      { type: 'set_provider', provider: 'jira' },
    );
    expect(tasksState.provider).toBe('jira');
    expect(tasksState.teamFilter).toBe('all');

    const skillsState = skillsCatalogReducer(
      { tab: 'all', search: '', repoURL: '', installedOverride: {}, selectedId: '' },
      { type: 'mark_installed', skillId: 'playwright-visual-audit' },
    );
    expect(skillsState.installedOverride['playwright-visual-audit']).toBe(true);
  });

  it('handles usage popover toggling, display mode switching, and settings section/pref updates', () => {
    let usage = usagePopoverReducer(
      { open: false, selectedHarnessId: null, displayMode: 'used', filterOpen: false, hiddenHarnesses: [] },
      { type: 'toggle_open' },
    );
    expect(usage.open).toBe(true);
    usage = usagePopoverReducer(usage, { type: 'toggle_display_mode' });
    expect(usage.displayMode).toBe('left');
    usage = usagePopoverReducer(usage, { type: 'toggle_harness_visibility', harnessId: 'opencode' });
    expect(usage.hiddenHarnesses).toEqual(['opencode']);

    const future = new Date(Date.now() + (2 * 86400 + 5 * 3600 + 60) * 1000).toISOString();
    expect(formatResetCountdown(future)).toMatch(/^2d 5h$/);

    let settings = settingsReducer(
      { activeSection: 'general', selectedProjectId: null, searchQuery: '', prefs: DEFAULT_LOCAL_PREFS },
      { type: 'select_section', section: 'accounts' },
    );
    expect(settings.activeSection).toBe('accounts');
    settings = settingsReducer(settings, { type: 'update_pref', patch: { pauseAllAutomations: true } });
    expect(settings.prefs.pauseAllAutomations).toBe(true);

    let termState = terminalTabsReducer(initialTerminalTabsUIState, { type: 'select_tab', id: 'term_1' });
    expect(termState.activeTabId).toBe('term_1');
    termState = terminalTabsReducer(termState, { type: 'start_rename', id: 'term_1', currentName: 'shell' });
    termState = terminalTabsReducer(termState, { type: 'set_rename_draft', value: 'dev-server' });
    expect(termState.renameDraft).toBe('dev-server');
    termState = terminalTabsReducer(termState, { type: 'mark_scope_autocreated', scopeKey: 'p1:t1:w1' });
    expect(termState.autoCreatedScopes['p1:t1:w1']).toBe(true);

    let edState = codeEditorReducer(initialCodeEditorState, {
      type: 'load_file',
      path: 'main.go',
      content: 'package main\n',
    });
    expect(edState.dirty).toBe(false);
    edState = codeEditorReducer(edState, { type: 'set_draft', content: 'package main\nfunc main() {}\n' });
    expect(edState.dirty).toBe(true);
    edState = codeEditorReducer(edState, { type: 'mark_saved', content: 'package main\nfunc main() {}\n' });
    expect(edState.dirty).toBe(false);
    edState = codeEditorReducer(edState, {
      type: 'set_lsp_sync',
      available: true,
      serverName: 'Go (gopls)',
      reason: '',
      diagnostics: [
        { range: { start: { line: 1, character: 0 }, end: { line: 1, character: 4 } }, severity: 1, message: 'undefined' },
      ],
    });
    expect(edState.diagnostics).toHaveLength(1);
    expect(edState.lspServerName).toBe('Go (gopls)');

    // Preserves unsaved draft across tab switches & evicts on tab close
    edState = codeEditorReducer(edState, { type: 'set_draft', content: 'package main\n// unsaved edit\n' });
    edState = codeEditorReducer(edState, { type: 'load_file', path: 'other.go', content: 'package other\n' });
    expect(edState.filePath).toBe('other.go');
    expect(edState.dirty).toBe(false);
    expect(edState.buffersByPath['main.go']?.dirty).toBe(true);

    edState = codeEditorReducer(edState, { type: 'load_file', path: 'main.go', content: 'package main\n' });
    expect(edState.draft).toBe('package main\n// unsaved edit\n');
    expect(edState.dirty).toBe(true);

    edState = codeEditorReducer(edState, { type: 'evict_buffer', path: 'main.go' });
    expect(edState.buffersByPath['main.go']).toBeUndefined();
  });
});
