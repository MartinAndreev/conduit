import { useMemo, useReducer } from 'react';
import type { EffectiveBotProfile, HarnessCatalogItemDTO, UpsertBotPayload } from '@/shared/api/types';
import { FALLBACK_HARNESS_CATALOG, slugifyHandle } from './useBotSettingsForm';

export interface BotsDirectoryState {
  search: string;
  showCreate: boolean;
  baseBotId: string;
  newName: string;
  newHandle: string;
  newRole: string;
  newHarness: string;
  newProviderId: string;
  newModel: string;
  newDesc: string;
  newAvatarImage: string;
  newSoul: string;
  newSkills: string[];
  newWritable: boolean;
}

export type BotsDirectoryAction =
  | { type: 'set_search'; search: string }
  | { type: 'toggle_create'; open?: boolean }
  | { type: 'set_draft'; patch: Partial<Omit<BotsDirectoryState, 'search' | 'showCreate'>> }
  | { type: 'apply_base_bot'; bot: EffectiveBotProfile | null }
  | { type: 'reset_draft_and_close' };

export function createInitialBotsDirectoryState(initialShowCreate: boolean): BotsDirectoryState {
  return {
    search: '',
    showCreate: initialShowCreate,
    baseBotId: '__none__',
    newName: '',
    newHandle: '',
    newRole: 'coder',
    newHarness: 'claude',
    newProviderId: 'anthropic',
    newModel: 'claude-sonnet-4-6',
    newDesc: '',
    newAvatarImage: '',
    newSoul: '',
    newSkills: [],
    newWritable: true,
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
    case 'apply_base_bot': {
      if (!action.bot) {
        return {
          ...state,
          baseBotId: '__none__',
          newSoul: '',
          newSkills: [],
        };
      }
      const b = action.bot;
      const mapped = b.mapping?.Target?.HarnessID || b.mapping?.harness;
      return {
        ...state,
        baseBotId: b.id,
        newName: state.newName || `${b.name} Copy`,
        newRole: b.role,
        newHarness: mapped || state.newHarness,
        newModel: b.mapping?.Target?.ModelID || b.mapping?.model || state.newModel,
        // Some harnesses have no provider, and the one of the draft is for another harness.
        newProviderId: mapped ? b.mapping?.Target?.ProviderID || '' : state.newProviderId,
        newDesc: b.description ?? '',
        newSoul: b.soul ?? '',
        newSkills: [...(b.skills ?? [])],
        newWritable: b.workspace_writable,
      };
    }
    case 'reset_draft_and_close':
      return createInitialBotsDirectoryState(false);
    default:
      return state;
  }
}

export function useBotsDirectory(
  bots: EffectiveBotProfile[],
  initialShowCreate: boolean,
  onCreateBot: (botId: string, payload: UpsertBotPayload) => void,
  harnessesCatalog?: HarnessCatalogItemDTO[],
) {
  const [state, dispatch] = useReducer(
    botsDirectoryReducer,
    initialShowCreate,
    createInitialBotsDirectoryState,
  );

  const effectiveCatalog = useMemo(
    () => (harnessesCatalog && harnessesCatalog.length > 0 ? harnessesCatalog : FALLBACK_HARNESS_CATALOG),
    [harnessesCatalog],
  );

  const modelsForHarness = useMemo(() => {
    const entry = effectiveCatalog.find((h) => h.id === state.newHarness);
    return entry?.models ?? [];
  }, [effectiveCatalog, state.newHarness]);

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
    const slug = slugifyHandle(state.newHandle || state.newName);
    if (!slug || !state.newName.trim()) return;
    const baseBot = state.baseBotId !== '__none__' ? bots.find((b) => b.id === state.baseBotId) : undefined;
    onCreateBot(slug, {
      name: state.newName.trim(),
      avatar: state.newName.trim().slice(0, 2).toUpperCase(),
      avatar_image: state.newAvatarImage || baseBot?.avatar_image || undefined,
      description: state.newDesc.trim() || baseBot?.description || 'Custom Conduit bot',
      role: state.newRole,
      enabled: true,
      workspace_writable: state.newWritable,
      skills: state.newSkills.length > 0 ? state.newSkills : undefined,
      schedule: baseBot?.schedule,
      notifications: baseBot?.notifications,
      soul: state.newSoul.trim() || undefined,
      harness_id: state.newHarness,
      provider_id: state.newHarness === 'opencode' ? state.newProviderId || 'openai' : state.newProviderId || undefined,
      model_id: state.newModel,
    });
    dispatch({ type: 'reset_draft_and_close' });
  };

  return {
    state,
    dispatch,
    effectiveCatalog,
    modelsForHarness,
    builtinBots,
    customBots,
    allBuiltinsEnabled,
    enabledBuiltinsCount,
    submitCreate,
  };
}
