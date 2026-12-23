import { useMemo, useReducer } from 'react';
import type { AutomationDTO } from '@/shared/api/types';

export const AUTOMATION_TEMPLATES = [
  {
    name: 'Weekday repo audit',
    prompt: 'Run the weekly dependency audit and summarize risky changes.',
    agent: 'claude' as const,
    scheduleLabel: 'Weekdays',
    timeLabel: '9:00 AM',
  },
  {
    name: 'Nightly race test & coverage',
    prompt: 'Run `go test -race ./...` in a fresh worktree and report any failing packages or race warnings.',
    agent: 'codex' as const,
    scheduleLabel: 'Every day',
    timeLabel: '2:00 AM',
  },
  {
    name: 'Stale PR & review triage',
    prompt: 'Inspect open PRs older than 48h, check CI logs, and prepare a summary in @assistant.',
    agent: 'opencode' as const,
    scheduleLabel: 'Every 4 hours',
    timeLabel: '10:00 AM',
  },
];

export interface AutomationsState {
  subTab: 'automations' | 'runs';
  search: string;
  showCreate: boolean;
  title: string;
  prompt: string;
  agent: AutomationDTO['agent'];
  openIn: 'terminal' | 'chat';
  host: string;
  target: string;
  workspaceMode: 'worktree' | 'new_run';
  sessionMode: 'fresh' | 'reuse';
  scheduleLabel: string;
  timeHour: string;
  timeMin: string;
  timePeriod: 'AM' | 'PM';
  graceLabel: string;
  templateIdx: number;
}

export type AutomationsAction =
  | { type: 'set_sub_tab'; tab: 'automations' | 'runs' }
  | { type: 'set_search'; search: string }
  | { type: 'set_show_create'; open: boolean }
  | { type: 'patch_form'; patch: Partial<AutomationsState> }
  | { type: 'toggle_time_period' }
  | { type: 'apply_next_template' };

export function createInitialAutomationsState(initialShowCreateModal: boolean): AutomationsState {
  return {
    subTab: 'automations',
    search: '',
    showCreate: initialShowCreateModal,
    title: 'Weekday repo audit',
    prompt: 'Run the weekly dependency audit and summarize risky changes.',
    agent: 'claude',
    openIn: 'chat',
    host: 'Local Mac',
    target: 'conduit-go',
    workspaceMode: 'worktree',
    sessionMode: 'fresh',
    scheduleLabel: 'Weekdays',
    timeHour: '9',
    timeMin: '00',
    timePeriod: 'AM',
    graceLabel: '12 hours',
    templateIdx: 0,
  };
}

export function automationsReducer(state: AutomationsState, action: AutomationsAction): AutomationsState {
  switch (action.type) {
    case 'set_sub_tab':
      return { ...state, subTab: action.tab };
    case 'set_search':
      return { ...state, search: action.search };
    case 'set_show_create':
      return { ...state, showCreate: action.open };
    case 'patch_form':
      return { ...state, ...action.patch };
    case 'toggle_time_period':
      return { ...state, timePeriod: state.timePeriod === 'AM' ? 'PM' : 'AM' };
    case 'apply_next_template': {
      const nextIdx = (state.templateIdx + 1) % AUTOMATION_TEMPLATES.length;
      const tpl = AUTOMATION_TEMPLATES[nextIdx];
      return {
        ...state,
        templateIdx: nextIdx,
        title: tpl.name,
        prompt: tpl.prompt,
        agent: tpl.agent,
        scheduleLabel: tpl.scheduleLabel,
      };
    }
    default:
      return state;
  }
}

export function useAutomationsState(
  automations: AutomationDTO[],
  initialShowCreateModal: boolean,
  onCreateAutomation?: (item: Omit<AutomationDTO, 'id'>) => void,
) {
  const [state, dispatch] = useReducer(
    automationsReducer,
    initialShowCreateModal,
    createInitialAutomationsState,
  );

  const filteredAutomations = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    if (!q) return automations;
    return automations.filter(
      (a) => a.name.toLowerCase().includes(q) || a.prompt.toLowerCase().includes(q),
    );
  }, [automations, state.search]);

  const handleCreate = () => {
    if (!state.title.trim() || !state.prompt.trim()) return;
    onCreateAutomation?.({
      name: state.title.trim(),
      prompt: state.prompt.trim(),
      agent: state.agent,
      openIn: state.openIn,
      host: state.host,
      target: state.target,
      workspaceMode: state.workspaceMode,
      sessionMode: state.sessionMode,
      scheduleLabel: state.scheduleLabel,
      timeLabel: `${state.timeHour}:${state.timeMin} ${state.timePeriod}`,
      graceLabel: state.graceLabel,
      enabled: true,
    });
    dispatch({ type: 'set_show_create', open: false });
  };

  return {
    state,
    dispatch,
    filteredAutomations,
    handleCreate,
  };
}
