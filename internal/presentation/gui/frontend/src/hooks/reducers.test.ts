import { describe, expect, it } from 'vitest';
import { initialWorkbenchNavState, workbenchNavReducer } from './useWorkbenchNavigation';
import { workbenchLayoutReducer } from './useWorkbenchLayout';
import { botSettingsFormReducer, createInitialBotSettingsState } from './useBotSettingsForm';
import { automationsReducer, createInitialAutomationsState } from './useAutomationsState';
import { tasksHubReducer } from './useTasksHub';
import { skillsCatalogReducer } from './useSkillsCatalog';
import { mockBots } from '@/lib/mock-data';

describe('Workbench pure reducers', () => {
  it('handles workbench navigation transitions and resets file/diff paths on thread change', () => {
    let state = workbenchNavReducer(initialWorkbenchNavState, { type: 'select_file', path: 'README.md' });
    state = workbenchNavReducer(state, {
      type: 'select_thread',
      projectId: 'proj_1',
      threadId: 'thr_1',
      worktreeId: 'wt_1',
    });
    expect(state.selectedFilePath).toBeUndefined();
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
});
