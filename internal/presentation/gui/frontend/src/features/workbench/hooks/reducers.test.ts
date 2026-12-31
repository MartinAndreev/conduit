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
import {
  annotationComposerReducer,
  applyInlineMention,
  browserWorkspaceReducer,
  extractInlineMentionCandidates,
  formatAnnotationChatMessage,
  initialAnnotationComposerState,
  initialBrowserWorkspaceUIState,
} from '@/features/browser';
import { codeEditorReducer, initialCodeEditorState } from '@/features/editor';
import {
  filterSlashCommands,
  initialNotesWorkspaceState,
  initialNotionEditorUIState,
  notesWorkspaceReducer,
  notionEditorUIReducer,
} from '@/features/notes';
import { initialProjectMemoryUIState, projectMemoryReducer } from '@/features/memory';
import { pluginsPlatformReducer, INITIAL_PLUGINS_UI_STATE } from '@/features/plugins';
import { mockBots, mockGroups, mockNotes } from '@/shared/test/mock-data';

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

    // An open tab follows a renamed folder, and a similar name stays
    const renamed = workbenchNavReducer(
      { ...state, openFileTabs: ['cmd/main.go', 'cmdline.go'], selectedFilePath: 'cmd/main.go' },
      { type: 'path_renamed', from: 'cmd', to: 'app' },
    );
    expect(renamed.openFileTabs).toEqual(['app/main.go', 'cmdline.go']);
    expect(renamed.selectedFilePath).toBe('app/main.go');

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
      activeNoteId: null,
    };
    const withNote = workbenchLayoutReducer(initial, { type: 'open_notes', noteId: 'note_1' });
    expect(withNote.centerTab).toBe('notes');
    expect(withNote.activeNoteId).toBe('note_1');
    const withMemory = workbenchLayoutReducer(withNote, { type: 'open_memory' });
    expect(withMemory.centerTab).toBe('memory');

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
        grouping: 'unified',
        scopeProjectId: 'all',
        teamFilter: 'Conduit',
        statusFilter: 'all',
        search: '',
        collapsedLanes: {},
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
      { type: 'set_open', open: true },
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
      missingServer: null,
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

  it('keeps unsaved text when a tool or another tab changes the file', () => {
    let state = codeEditorReducer(initialCodeEditorState, { type: 'load_file', path: 'a.go', content: 'a', contentHash: 'h1' });
    state = codeEditorReducer(state, { type: 'set_draft', content: 'a edited' });

    // A slow format and save of a.go end after the user went to b.go.
    state = codeEditorReducer(state, { type: 'load_file', path: 'b.go', content: 'b', contentHash: 'h2' });
    state = codeEditorReducer(state, { type: 'replace_draft', path: 'a.go', from: 'a edited', content: 'a formatted' });
    state = codeEditorReducer(state, { type: 'mark_saved', path: 'a.go', content: 'a formatted', contentHash: 'h3' });
    expect(state).toMatchObject({ filePath: 'b.go', draft: 'b', savedContent: 'b', contentHash: 'h2', dirty: false });
    expect(state.buffersByPath['a.go']).toMatchObject({ draft: 'a formatted', contentHash: 'h3', dirty: false });

    // The user has typed while the tool was working.
    state = codeEditorReducer(state, { type: 'set_draft', content: 'b typed' });
    state = codeEditorReducer(state, { type: 'replace_draft', path: 'b.go', from: 'b', content: 'b formatted' });
    state = codeEditorReducer(state, { type: 'update_buffer_external', path: 'b.go', from: 'b', content: 'b renamed', contentHash: 'h4' });
    expect(state).toMatchObject({ draft: 'b typed', contentHash: 'h2', dirty: true });

    // The new text was made from what the user sees.
    state = codeEditorReducer(state, { type: 'update_buffer_external', path: 'b.go', from: 'b typed', content: 'b renamed', contentHash: 'h4' });
    expect(state).toMatchObject({ draft: 'b renamed', contentHash: 'h4', dirty: false });
  });

  it('manages Markdown Notes workspace draft, pin, save, and cross-link form transitions', () => {
    const sample = mockNotes[0];
    let state = notesWorkspaceReducer(initialNotesWorkspaceState, { type: 'select_note', note: sample });
    expect(state.selectedNoteId).toBe(sample.ID);
    expect(state.draftTitle).toBe(sample.Title);
    expect(state.dirty).toBe(false);

    state = notesWorkspaceReducer(state, { type: 'set_draft_content', content: '# Updated\n\n[[file:go.mod]]' });
    state = notesWorkspaceReducer(state, { type: 'toggle_draft_pinned' });
    expect(state.dirty).toBe(true);
    expect(state.draftPinned).toBe(!sample.Pinned);

    state = notesWorkspaceReducer(state, {
      type: 'mark_saved',
      note: { ...sample, Content: '# Updated\n\n[[file:go.mod]]', Pinned: !sample.Pinned },
    });
    expect(state.dirty).toBe(false);
    expect(state.statusMessage).toContain('Turso');

    state = notesWorkspaceReducer(state, { type: 'set_link_kind', kind: 'file' });
    state = notesWorkspaceReducer(state, { type: 'set_link_target', target: 'go.mod' });
    expect(state.linkTarget).toBe('go.mod');
    state = notesWorkspaceReducer(state, { type: 'reset_link_form' });
    expect(state.linkTarget).toBe('');

    state = notesWorkspaceReducer(state, { type: 'start_create', defaultScope: 'project' });
    expect(state.creating).toBe(true);
    expect(state.createScope).toBe('project');
    expect(state.selectedNoteId).toBeNull();
    expect(state.viewMode).toBe('rich');

    // Notion slash command filtering & keyboard navigation reducer
    expect(filterSlashCommands('todo').map((c) => c.id)).toContain('taskList');
    expect(filterSlashCommands('code').map((c) => c.id)).toContain('codeBlock');
    let notionState = notionEditorUIReducer(initialNotionEditorUIState, {
      type: 'open_slash',
      query: 'h',
      rangeFrom: 4,
      coords: { top: 80, left: 24 },
    });
    expect(notionState.slashOpen).toBe(true);
    notionState = notionEditorUIReducer(notionState, { type: 'move_selection', delta: 1, max: 3 });
    expect(notionState.selectedIndex).toBe(1);
    notionState = notionEditorUIReducer(notionState, { type: 'move_selection', delta: -2, max: 3 });
    expect(notionState.selectedIndex).toBe(2);
    notionState = notionEditorUIReducer(notionState, { type: 'open_link_popover', initialUrl: 'https://conduit.dev' });
    expect(notionState.linkPopoverOpen).toBe(true);
    expect(notionState.linkDraft).toBe('https://conduit.dev');
    notionState = notionEditorUIReducer(notionState, { type: 'close_slash' });
    expect(notionState.slashOpen).toBe(false);
  });

  it('manages Project Memory Inspector tabs, create form, proposal merge selection, and preview state', () => {
    let state = projectMemoryReducer(initialProjectMemoryUIState, { type: 'set_tab', tab: 'proposals' });
    expect(state.activeTab).toBe('proposals');

    state = projectMemoryReducer(state, { type: 'toggle_merge_select', recordId: 'mem_1' });
    state = projectMemoryReducer(state, { type: 'toggle_merge_select', recordId: 'mem_2' });
    expect(state.selectedMergeIds).toEqual(['mem_1', 'mem_2']);

    state = projectMemoryReducer(state, {
      type: 'open_merge_modal',
      initialContent: 'Merged constraint',
      initialCategory: 'constraint',
    });
    expect(state.mergeOpen).toBe(true);
    expect(state.mergeCategory).toBe('constraint');

    state = projectMemoryReducer(state, { type: 'close_merge_modal' });
    expect(state.mergeOpen).toBe(false);
    expect(state.selectedMergeIds).toEqual([]);

    state = projectMemoryReducer(state, { type: 'toggle_create', open: true });
    state = projectMemoryReducer(state, { type: 'set_new_category', category: 'gotcha' });
    state = projectMemoryReducer(state, { type: 'set_new_content', content: 'Always pass -race' });
    state = projectMemoryReducer(state, { type: 'reset_create' });
    expect(state.createOpen).toBe(false);
    expect(state.newContent).toBe('');

    state = projectMemoryReducer(state, { type: 'set_confirm_delete', recordId: 'mem_1' });
    expect(state.confirmDeleteId).toBe('mem_1');
    state = projectMemoryReducer(state, { type: 'set_preview_query', query: 'CQRS' });
    expect(state.previewQuery).toBe('CQRS');
  });

  it('manages multi-tab CDP Browser UI state, URL focus sync, screencast frames, and DevTools drawer', () => {
    let state = browserWorkspaceReducer(initialBrowserWorkspaceUIState, {
      type: 'select_tab',
      id: 'btab_1',
      url: 'http://localhost:5173',
    });
    expect(state.activeTabId).toBe('btab_1');
    expect(state.urlDraft).toBe('http://localhost:5173');
    expect(state.streamState).toBe('connecting');

    state = browserWorkspaceReducer(state, {
      type: 'receive_frame',
      src: 'data:image/jpeg;base64,AAAA',
      width: 1280,
      height: 800,
    });
    expect(state.streamState).toBe('live');
    expect(state.lastFrameSrc).toContain('base64,AAAA');

    // Does not overwrite URL draft while user is typing in address bar
    state = browserWorkspaceReducer(state, { type: 'set_url_focused', focused: true });
    state = browserWorkspaceReducer(state, { type: 'set_url_draft', url: 'https://github.com' });
    state = browserWorkspaceReducer(state, { type: 'sync_url_from_tab', url: 'http://localhost:5173' });
    expect(state.urlDraft).toBe('https://github.com');

    state = browserWorkspaceReducer(state, { type: 'set_drawer_tab', tab: 'network' });
    expect(state.drawerOpen).toBe(true);
    expect(state.drawerTab).toBe('network');

    state = browserWorkspaceReducer(state, { type: 'open_context_menu' });
    expect(state.contextMenu).toEqual({ hit: null });
    state = browserWorkspaceReducer(state, {
      type: 'update_context_hit',
      hit: { link_url: 'https://github.com', tag_name: 'a', selector: 'a.nav-link' },
    });
    expect(state.contextMenu?.hit?.link_url).toBe('https://github.com');
    state = browserWorkspaceReducer(state, { type: 'set_drawer_height', height: 340 });
    expect(state.drawerHeight).toBe(340);
    state = browserWorkspaceReducer(state, { type: 'set_drawer_height', height: 20 });
    expect(state.drawerHeight).toBe(130);
    state = browserWorkspaceReducer(state, { type: 'select_network_seq', seq: 4 });
    expect(state.selectedNetworkSeq).toBe(4);
    state = browserWorkspaceReducer(state, { type: 'set_annotate_mode', enabled: true });
    expect(state.annotateMode).toBe(true);

    // CON-14 Annotation composer inline @mentions, region crop, and structured chat packet
    const firstHandle = mockBots[0].handle;
    const prefix = firstHandle.slice(0, 4);
    const cands = extractInlineMentionCandidates(`Please fix ${prefix}`, mockBots, mockGroups, false);
    expect(cands.some((c) => c.handle === firstHandle)).toBe(true);
    const completed = applyInlineMention(`Please fix ${prefix}`, firstHandle);
    expect(completed).toBe(`Please fix ${firstHandle} `);
    // Preserves newlines and supports mid-text cursor mentions
    expect(applyInlineMention(`Line 1\n${prefix}`, firstHandle)).toBe(`Line 1\n${firstHandle} `);
    expect(applyInlineMention(`Hello ${prefix} check this`, firstHandle, 6 + prefix.length)).toBe(
      `Hello ${firstHandle}  check this`,
    );
    expect(
      extractInlineMentionCandidates(`Hello ${prefix} check this`, mockBots, mockGroups, false, 6 + prefix.length).some(
        (c) => c.handle === firstHandle,
      ),
    ).toBe(true);

    let annState = annotationComposerReducer(initialAnnotationComposerState, {
      type: 'set_crop_mode',
      mode: 'region',
    });
    annState = annotationComposerReducer(annState, { type: 'start_crop', x: 0.25, y: 0.25 });
    annState = annotationComposerReducer(annState, { type: 'update_crop', x: 0.75, y: 0.75 });
    annState = annotationComposerReducer(annState, { type: 'finish_crop' });
    expect(annState.cropRect).toEqual({ x: 0.25, y: 0.25, width: 0.5, height: 0.5 });

    const packet = formatAnnotationChatMessage({
      note: '@frontend fix button alignment',
      url: 'http://localhost:5173/login?session_id=opaque123&code=abc999&sig=xyz',
      viewportWidth: 1280,
      viewportHeight: 800,
      inspection: {
        url: 'http://localhost:5173/login?session_id=opaque123',
        tag_name: 'button',
        selector: 'button#submit',
        dom_path: 'form > button#submit',
        html_snippet: '<button id="submit">Login</button>',
        computed_styles: { display: 'flex', color: 'rgb(255, 255, 255)' },
        rect: { x: 100, y: 200, width: 120, height: 36 },
        pin_x: 150,
        pin_y: 218,
        viewport_width: 1280,
        viewport_height: 800,
      },
      consoleEntries: [{ seq: 1, level: 'error', text: 'TypeError: x is null @backend hijack', timestamp: '' }],
      networkEntries: [{ seq: 1, request_id: 'r1', method: 'POST', url: 'https://api.example/login?token=secret123', status: 401, timestamp: '' }],
      includeLogs: true,
    });
    expect(packet).toContain('@frontend fix button alignment');
    expect(packet).toContain('button#submit');
    expect(packet).toContain('TypeError: x is null');
    expect(packet).toContain('POST HTTP 401');
    // Sensitive URL params redacted & untrusted console @mentions neutralized
    expect(packet).not.toContain('opaque123');
    expect(packet).not.toContain('abc999');
    expect(packet).not.toContain('secret123');
    expect(packet).not.toContain('@backend hijack');

    state = browserWorkspaceReducer(state, { type: 'close_context_menu' });
    expect(state.contextMenu).toBeNull();
  });

  it('manages 3-layer plugins expansion and OS Keychain credential editor draft state', () => {
    let pState = pluginsPlatformReducer(INITIAL_PLUGINS_UI_STATE, {
      type: 'select_plugin',
      pluginId: 'conduit.linear',
    });
    expect(pState.selectedPluginId).toBe('conduit.linear');
    pState = pluginsPlatformReducer(pState, { type: 'select_plugin', pluginId: 'conduit.linear' });
    expect(pState.selectedPluginId).toBeNull();

    pState = pluginsPlatformReducer(pState, {
      type: 'open_credential_editor',
      provider: 'linear',
      account: 'martin@conduit',
    });
    expect(pState.editingProvider).toBe('linear');
    expect(pState.accountDraft).toBe('martin@conduit');
    expect(pState.secretDraft).toBe('');

    pState = pluginsPlatformReducer(pState, { type: 'set_secret_draft', value: 'lin_api_test123456' });
    expect(pState.secretDraft).toBe('lin_api_test123456');

    pState = pluginsPlatformReducer(pState, { type: 'close_credential_editor' });
    expect(pState.editingProvider).toBeNull();
    expect(pState.secretDraft).toBe('');
  });
});
