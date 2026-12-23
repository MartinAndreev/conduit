import { useMemo, useReducer } from 'react';
import type { EffectiveBotProfile, UpsertBotPayload } from '@/lib/types';

export interface BotsDirectoryState {
  search: string;
  showCreate: boolean;
  newName: string;
  newHandle: string;
  newRole: string;
  newHarness: string;
  newModel: string;
  newDesc: string;
  newAvatarImage: string;
}

export type BotsDirectoryAction =
  | { type: 'set_search'; search: string }
  | { type: 'toggle_create'; open?: boolean }
  | { type: 'set_draft'; patch: Partial<Omit<BotsDirectoryState, 'search' | 'showCreate'>> }
  | { type: 'reset_draft_and_close' };

export function createInitialBotsDirectoryState(initialShowCreate: boolean): BotsDirectoryState {
  return {
    search: '',
    showCreate: initialShowCreate,
    newName: '',
    newHandle: '',
    newRole: 'coder',
    newHarness: 'claude',
    newModel: 'claude-sonnet-4',
    newDesc: '',
    newAvatarImage: '',
  };
}

export function botsDirectoryReducer(state: BotsDirectoryState, action: BotsDirectoryAction): BotsDirectoryState {
  switch (action.type) {
    case 'set_search':
      return { ...state, search: action.search };
    case 'toggle_create':
      return { ...state, showCreate: action.open ?? !state.showCreate };
    case 'set_draft':
      return { ...state, ...action.patch };
    case 'reset_draft_and_close':
      return {
        ...state,
        showCreate: false,
        newName: '',
        newHandle: '',
        newDesc: '',
        newAvatarImage: '',
      };
    default:
      return state;
  }
}

export function useBotsDirectory(
  bots: EffectiveBotProfile[],
  initialShowCreate: boolean,
  onCreateBot: (botId: string, payload: UpsertBotPayload) => void,
) {
  const [state, dispatch] = useReducer(
    botsDirectoryReducer,
    initialShowCreate,
    createInitialBotsDirectoryState,
  );

  const filtered = useMemo(() => {
    const q = state.search.trim().toLowerCase();
    if (!q) return bots;
    return bots.filter(
      (b) =>
        b.name.toLowerCase().includes(q) ||
        b.handle.toLowerCase().includes(q) ||
        (b.description ?? '').toLowerCase().includes(q),
    );
  }, [bots, state.search]);

  const builtinBots = useMemo(
    () => filtered.filter((b) => b.is_builtin ?? b.primary_source === 'builtin'),
    [filtered],
  );
  const customBots = useMemo(
    () => filtered.filter((b) => !(b.is_builtin ?? b.primary_source === 'builtin')),
    [filtered],
  );

  const allBuiltinsEnabled = builtinBots.length > 0 && builtinBots.every((b) => b.enabled);
  const enabledBuiltinsCount = builtinBots.filter((b) => b.enabled).length;

  const submitCreate = () => {
    const slug = (state.newHandle || state.newName)
      .toLowerCase()
      .replace(/^@/, '')
      .replace(/[^a-z0-9_-]+/g, '-')
      .replace(/^-+|-+$/g, '');
    if (!slug || !state.newName.trim()) return;
    onCreateBot(slug, {
      name: state.newName.trim(),
      avatar: state.newName.trim().slice(0, 2).toUpperCase(),
      avatar_image: state.newAvatarImage || undefined,
      description: state.newDesc.trim() || 'Custom Conduit bot',
      role: state.newRole,
      enabled: true,
      workspace_writable: state.newRole === 'coder',
      harness_id: state.newHarness,
      model_id: state.newModel,
    });
    dispatch({ type: 'reset_draft_and_close' });
  };

  return {
    state,
    dispatch,
    builtinBots,
    customBots,
    allBuiltinsEnabled,
    enabledBuiltinsCount,
    submitCreate,
  };
}
