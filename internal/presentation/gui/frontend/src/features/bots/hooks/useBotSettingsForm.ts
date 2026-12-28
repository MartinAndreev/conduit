import { useEffect, useMemo, useReducer, useRef } from 'react';
import type {
  BotNotificationSettings,
  BotScheduleSettings,
  EffectiveBotProfile,
  HarnessCatalogItemDTO,
  HarnessModelOptionDTO,
  UpsertBotPayload,
} from '@/shared/api/types';

export const FALLBACK_HARNESS_CATALOG: HarnessCatalogItemDTO[] = [
  {
    id: 'claude',
    label: 'Claude',
    installed: true,
    supports_read_only: false,
    permission_modes: [
      { id: 'plan', label: 'Plan (read-only analysis)', writable: false },
      { id: 'acceptEdits', label: 'Accept edits (approval-gated)', writable: true },
      { id: 'auto', label: 'Auto (sandboxed tools)', writable: true },
    ],
    models: [
      { id: 'claude-opus-4-6', label: 'claude-opus-4-6', provider_id: 'anthropic' },
      { id: 'claude-sonnet-4-6', label: 'claude-sonnet-4-6', provider_id: 'anthropic' },
      { id: 'claude-haiku-4-5', label: 'claude-haiku-4-5', provider_id: 'anthropic' },
    ],
  },
  {
    id: 'codex',
    label: 'Codex',
    installed: true,
    supports_read_only: true,
    permission_modes: [
      { id: 'read-only', label: 'Read-only sandbox (safe audit)', writable: false },
      { id: 'workspace-write', label: 'Workspace write (approval-gated)', writable: true },
      { id: 'full-access', label: 'Full access (unrestricted)', writable: true },
    ],
    models: [
      { id: 'gpt-5.3-codex', label: 'gpt-5.3-codex', provider_id: 'openai' },
      { id: 'gpt-5.2-codex', label: 'gpt-5.2-codex', provider_id: 'openai' },
      { id: 'o4-mini', label: 'o4-mini', provider_id: 'openai' },
    ],
  },
  {
    id: 'opencode',
    label: 'OpenCode',
    installed: true,
    supports_read_only: false,
    permission_modes: [
      { id: 'ask', label: 'Ask before write (approval-gated)', writable: true },
      { id: 'auto', label: 'Workspace write (auto)', writable: true },
    ],
    models: [
      { id: 'gemini-2.5-pro', label: 'google/gemini-2.5-pro', provider_id: 'google' },
      { id: 'deepseek-r1', label: 'deepseek/deepseek-r1', provider_id: 'deepseek' },
    ],
  },
  {
    id: 'antigravity',
    label: 'Antigravity',
    installed: true,
    supports_read_only: false,
    permission_modes: [
      { id: 'plan', label: 'Plan (read-only)', writable: false },
      { id: 'accept-edits', label: 'Accept edits (approval-gated)', writable: true },
      { id: 'auto', label: 'Auto (full tools)', writable: true },
    ],
    models: [
      { id: 'gemini-neon', label: 'Gemini Neon', provider_id: 'google' },
      { id: 'gemini-carbon', label: 'Gemini Carbon', provider_id: 'google' },
      { id: 'gemini-helium', label: 'Gemini Helium', provider_id: 'google' },
      { id: 'gemini-hydrogen', label: 'Gemini Hydrogen', provider_id: 'google' },
    ],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
  },
];

export const PRESET_AVATARS = ['🤖', '🦊', '🦉', '⚡', '🛡️', '🧪', '🎨', '🧠'];

export function slugifyHandle(input: string): string {
  return input
    .toLowerCase()
    .replace(/^@+/, '')
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48);
}

export type BotSaveStatus = 'idle' | 'saving' | 'saved' | 'error';

export interface BotSettingsFormState {
  name: string;
  handleSlug: string;
  handleManuallyEdited: boolean;
  avatar: string;
  avatarImage: string;
  description: string;
  enabled: boolean;
  harness: string;
  providerId: string;
  model: string;
  effort: string;
  speedMode: string;
  contextWindowTokens: number;
  workspaceWritable: boolean;
  browserAccess: boolean;
  projectScope: string;
  excludedProjects: string[];
  accessPolicy: 'only_you' | 'all_threads' | 'mentioned_only';
  selectedSkills: string[];
  schedule: BotScheduleSettings;
  notifications: BotNotificationSettings;
  showAvatarPicker: boolean;
  showToolsDetail: boolean;
  saveStatus: BotSaveStatus;
  saveError: string | null;
  savedSnapshot: string;
}

export type BotSettingsFormAction =
  | { type: 'reset_from_bot'; bot: EffectiveBotProfile; catalog: HarnessCatalogItemDTO[] }
  | { type: 'set_name'; name: string; isBuiltin: boolean }
  | { type: 'set_handle_slug'; value: string }
  | { type: 'set_field'; patch: Partial<BotSettingsFormState> }
  | { type: 'set_harness'; harness: string; catalog?: HarnessCatalogItemDTO[] }
  | { type: 'set_model'; model: string; providerId?: string }
  | { type: 'select_preset_avatar'; emoji: string }
  | { type: 'set_uploaded_avatar'; dataUrl: string }
  | { type: 'toggle_skill'; skillId: string }
  | { type: 'toggle_excluded_project'; projectId: string }
  | { type: 'patch_schedule'; patch: Partial<BotScheduleSettings> }
  | { type: 'patch_notifications'; patch: Partial<BotNotificationSettings> }
  | { type: 'toggle_avatar_picker' }
  | { type: 'toggle_tools_detail' }
  | { type: 'save_start' }
  | { type: 'save_success'; snapshot: string }
  | { type: 'save_error'; message: string }
  | { type: 'save_clear_status' };

function firstModelFor(harness: string, catalog: HarnessCatalogItemDTO[]): HarnessModelOptionDTO {
  const entry = catalog.find((h) => h.id === harness);
  if (entry && entry.models.length > 0) return entry.models[0];
  const fb = FALLBACK_HARNESS_CATALOG.find((h) => h.id === harness);
  if (fb && fb.models.length > 0) return fb.models[0];
  return { id: 'default', label: 'default' };
}

export function createInitialBotSettingsState(
  bot: EffectiveBotProfile,
  catalog: HarnessCatalogItemDTO[] = FALLBACK_HARNESS_CATALOG,
): BotSettingsFormState {
  const harness = bot.mapping?.Target?.HarnessID || bot.mapping?.harness || 'claude';
  const defaultModel = firstModelFor(harness, catalog);
  const mappedModel = bot.mapping?.Target?.ModelID || bot.mapping?.model || defaultModel.id;
  const mappedProvider = bot.mapping?.Target?.ProviderID || defaultModel.provider_id || '';
  const mappedVariant = bot.mapping?.Target?.Variant || bot.mapping?.variant || 'medium';
  const mappedSpeedMode = bot.mapping?.Target?.SpeedMode || bot.mapping?.speed_mode || '';
  const mappedContextWindow =
    bot.mapping?.Target?.ContextWindowTokens ?? bot.mapping?.context_window_tokens ?? 0;
  const initial: BotSettingsFormState = {
    name: bot.name,
    handleSlug: bot.id,
    handleManuallyEdited: false,
    avatar: bot.avatar ?? bot.name.slice(0, 2).toUpperCase(),
    avatarImage: bot.avatar_image ?? '',
    description: bot.description ?? '',
    enabled: bot.enabled,
    harness,
    providerId: mappedProvider,
    model: mappedModel,
    effort: mappedVariant,
    speedMode: mappedSpeedMode,
    contextWindowTokens: mappedContextWindow,
    workspaceWritable: bot.workspace_writable,
    browserAccess:
      !(bot.denied_capabilities ?? []).includes('browser.control') &&
      !(bot.denied_capabilities ?? []).includes('browser.read'),
    projectScope: bot.project_scope ?? '',
    excludedProjects: bot.excluded_projects ?? [],
    accessPolicy: bot.access_policy ?? 'only_you',
    selectedSkills: bot.skills ?? [],
    schedule: {
      look_around_enabled: bot.schedule?.look_around_enabled ?? false,
      look_around_interval: bot.schedule?.look_around_interval ?? '4h',
      memory_upkeep_enabled: bot.schedule?.memory_upkeep_enabled ?? true,
      memory_upkeep_cadence: bot.schedule?.memory_upkeep_cadence ?? 'daily',
      stale_after_days: bot.schedule?.stale_after_days ?? 5,
    },
    notifications: {
      mute_all: bot.notifications?.mute_all ?? false,
      needs_permission: bot.notifications?.needs_permission ?? true,
      task_complete: bot.notifications?.task_complete ?? true,
      couldnt_finish: bot.notifications?.couldnt_finish ?? true,
    },
    showAvatarPicker: false,
    showToolsDetail: false,
    saveStatus: 'idle',
    saveError: null,
    savedSnapshot: '',
  };
  initial.savedSnapshot = JSON.stringify(buildUpsertBotPayload(bot, initial));
  return initial;
}

function clearFeedback(state: BotSettingsFormState): Pick<BotSettingsFormState, 'saveStatus' | 'saveError'> {
  if (state.saveStatus === 'saved' || state.saveStatus === 'error') {
    return { saveStatus: 'idle', saveError: null };
  }
  return { saveStatus: state.saveStatus, saveError: state.saveError };
}

export function botSettingsFormReducer(
  state: BotSettingsFormState,
  action: BotSettingsFormAction,
): BotSettingsFormState {
  switch (action.type) {
    case 'reset_from_bot':
      return createInitialBotSettingsState(action.bot, action.catalog);
    case 'set_name': {
      const next: BotSettingsFormState = { ...state, ...clearFeedback(state), name: action.name };
      if (!action.isBuiltin && !state.handleManuallyEdited) {
        const derived = slugifyHandle(action.name);
        if (derived) next.handleSlug = derived;
      }
      return next;
    }
    case 'set_handle_slug':
      return {
        ...state,
        ...clearFeedback(state),
        handleSlug: slugifyHandle(action.value),
        handleManuallyEdited: true,
      };
    case 'set_field':
      return { ...state, ...clearFeedback(state), ...action.patch };
    case 'set_harness': {
      const cat = action.catalog && action.catalog.length > 0 ? action.catalog : FALLBACK_HARNESS_CATALOG;
      const first = firstModelFor(action.harness, cat);
      return {
        ...state,
        ...clearFeedback(state),
        harness: action.harness,
        model: first.id,
        providerId: first.provider_id ?? '',
      };
    }
    case 'set_model':
      return {
        ...state,
        ...clearFeedback(state),
        model: action.model,
        providerId: action.providerId ?? state.providerId,
      };
    case 'select_preset_avatar':
      return { ...state, ...clearFeedback(state), avatarImage: '', avatar: action.emoji };
    case 'set_uploaded_avatar':
      return { ...state, ...clearFeedback(state), avatarImage: action.dataUrl, showAvatarPicker: false };
    case 'toggle_skill':
      return {
        ...state,
        ...clearFeedback(state),
        selectedSkills: state.selectedSkills.includes(action.skillId)
          ? state.selectedSkills.filter((id) => id !== action.skillId)
          : [...state.selectedSkills, action.skillId],
      };
    case 'toggle_excluded_project':
      return {
        ...state,
        ...clearFeedback(state),
        excludedProjects: state.excludedProjects.includes(action.projectId)
          ? state.excludedProjects.filter((id) => id !== action.projectId)
          : [...state.excludedProjects, action.projectId],
      };
    case 'patch_schedule':
      return { ...state, ...clearFeedback(state), schedule: { ...state.schedule, ...action.patch } };
    case 'patch_notifications':
      return { ...state, ...clearFeedback(state), notifications: { ...state.notifications, ...action.patch } };
    case 'toggle_avatar_picker':
      return { ...state, showAvatarPicker: !state.showAvatarPicker };
    case 'toggle_tools_detail':
      return { ...state, showToolsDetail: !state.showToolsDetail };
    case 'save_start':
      return { ...state, saveStatus: 'saving', saveError: null };
    case 'save_success':
      return { ...state, saveStatus: 'saved', saveError: null, savedSnapshot: action.snapshot };
    case 'save_error':
      return { ...state, saveStatus: 'error', saveError: action.message };
    case 'save_clear_status':
      return state.saveStatus === 'saved' ? { ...state, saveStatus: 'idle' } : state;
    default:
      return state;
  }
}

export async function resizeDataURLToAvatar(rawDataUrl: string): Promise<string> {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      const size = 128;
      const canvas = document.createElement('canvas');
      canvas.width = size;
      canvas.height = size;
      const ctx = canvas.getContext('2d');
      if (!ctx) {
        resolve(rawDataUrl);
        return;
      }
      const scale = Math.max(size / img.width, size / img.height);
      const w = img.width * scale;
      const h = img.height * scale;
      ctx.drawImage(img, (size - w) / 2, (size - h) / 2, w, h);
      const png = canvas.toDataURL('image/png');
      if (png.length <= 44_000) {
        resolve(png);
        return;
      }
      resolve(canvas.toDataURL('image/jpeg', 0.84));
    };
    img.onerror = () => resolve(rawDataUrl);
    img.src = rawDataUrl;
  });
}

export async function resizeImageToDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error('Failed to read image'));
    reader.onload = () => {
      void resizeDataURLToAvatar(String(reader.result)).then(resolve);
    };
    reader.readAsDataURL(file);
  });
}

export async function pickNativeImageAvatar(): Promise<string | null> {
  const picker = window.go?.main?.App?.PickImageDataURL;
  if (!picker) return null;
  const raw = await picker();
  if (!raw) return '';
  if (raw.length <= 64_000) {
    return raw;
  }
  return resizeDataURLToAvatar(raw);
}

export function buildUpsertBotPayload(bot: EffectiveBotProfile, state: BotSettingsFormState): UpsertBotPayload {
  const renamed = !bot.is_builtin && state.handleSlug && state.handleSlug !== bot.id ? state.handleSlug : undefined;
  const nonBrowserDenied = (bot.denied_capabilities ?? []).filter(
    (c) => c !== 'browser.read' && c !== 'browser.control',
  );
  const deniedCapabilities = state.browserAccess
    ? nonBrowserDenied
    : [...nonBrowserDenied, 'browser.read', 'browser.control'];
  return {
    new_id: renamed,
    name: state.name.trim() || bot.name,
    avatar: state.avatar.trim(),
    avatar_image: state.avatarImage,
    description: state.description.trim(),
    enabled: state.enabled,
    workspace_writable: state.workspaceWritable,
    denied_capabilities: deniedCapabilities,
    project_scope: state.projectScope,
    excluded_projects: state.excludedProjects,
    access_policy: state.accessPolicy,
    skills: state.selectedSkills,
    schedule: state.schedule,
    notifications: state.notifications,
    harness_id: state.harness,
    provider_id: state.harness === 'opencode' ? state.providerId || 'openai' : state.providerId || undefined,
    model_id: state.model,
    variant: state.effort || undefined,
    speed_mode: state.speedMode || undefined,
    context_window_tokens: state.contextWindowTokens,
  };
}

export function useBotSettingsForm(
  bot: EffectiveBotProfile,
  onSave: (botId: string, payload: UpsertBotPayload) => void | Promise<void>,
  harnessesCatalog?: HarnessCatalogItemDTO[],
) {
  const effectiveCatalog = useMemo(
    () => (harnessesCatalog && harnessesCatalog.length > 0 ? harnessesCatalog : FALLBACK_HARNESS_CATALOG),
    [harnessesCatalog],
  );

  const [state, dispatch] = useReducer(
    botSettingsFormReducer,
    { bot, catalog: effectiveCatalog },
    ({ bot: b, catalog }) => createInitialBotSettingsState(b, catalog),
  );

  const savedTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    dispatch({ type: 'reset_from_bot', bot, catalog: effectiveCatalog });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [bot.id]);

  useEffect(() => {
    return () => {
      if (savedTimerRef.current) clearTimeout(savedTimerRef.current);
    };
  }, []);

  const activeHarness = useMemo(
    () => effectiveCatalog.find((h) => h.id === state.harness) ?? effectiveCatalog[0],
    [effectiveCatalog, state.harness],
  );

  const modelsForHarness = useMemo(() => {
    const base = activeHarness?.models ?? [];
    if (state.model && !base.some((m) => m.id === state.model)) {
      return [{ id: state.model, label: state.model, provider_id: state.providerId }, ...base];
    }
    return base;
  }, [activeHarness, state.model, state.providerId]);

  const currentSnapshot = useMemo(
    () => JSON.stringify(buildUpsertBotPayload(bot, state)),
    [bot, state],
  );
  const isDirty = currentSnapshot !== state.savedSnapshot;

  const handleSave = async () => {
    if (state.saveStatus === 'saving') return;
    if (savedTimerRef.current) {
      clearTimeout(savedTimerRef.current);
      savedTimerRef.current = null;
    }
    const payload = buildUpsertBotPayload(bot, state);
    const snapshot = JSON.stringify(payload);
    dispatch({ type: 'save_start' });
    try {
      await Promise.resolve(onSave(bot.id, payload));
      dispatch({ type: 'save_success', snapshot });
      savedTimerRef.current = setTimeout(() => {
        dispatch({ type: 'save_clear_status' });
      }, 2500);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to save bot settings';
      dispatch({ type: 'save_error', message: msg });
    }
  };

  const handleUploadFile = async (file: File) => {
    try {
      const dataUrl = await resizeImageToDataURL(file);
      dispatch({ type: 'set_uploaded_avatar', dataUrl });
    } catch {
      // ignore unreadable image
    }
  };

  const handlePickPhoto = async (fallbackClick: () => void) => {
    if (!window.go?.main?.App?.PickImageDataURL) {
      fallbackClick();
      return;
    }
    try {
      const nativeResult = await pickNativeImageAvatar();
      if (nativeResult) {
        dispatch({ type: 'set_uploaded_avatar', dataUrl: nativeResult });
      }
    } catch (err) {
      dispatch({
        type: 'save_error',
        message: err instanceof Error ? err.message : 'Failed to load selected image',
      });
    }
  };

  return {
    state,
    dispatch,
    effectiveCatalog,
    activeHarness,
    modelsForHarness,
    isDirty,
    handleSave,
    handleUploadFile,
    handlePickPhoto,
  };
}
