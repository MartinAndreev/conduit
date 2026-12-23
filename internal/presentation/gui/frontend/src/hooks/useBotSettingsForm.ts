import { useEffect, useReducer } from 'react';
import type {
  BotNotificationSettings,
  BotScheduleSettings,
  EffectiveBotProfile,
  UpsertBotPayload,
} from '@/lib/types';

export const HARNESS_MODELS: Record<string, string[]> = {
  claude: ['claude-sonnet-4', 'claude-opus-4', 'claude-haiku-4'],
  codex: ['gpt-5.3-codex', 'gpt-5.2-codex', 'o4-mini'],
  opencode: ['gemini-2.5-pro', 'deepseek-r1', 'qwen3-coder'],
  antigravity: ['gemini-neon-high', 'gemini-carbon-medium'],
};

export const PRESET_AVATARS = ['🤖', '🦊', '🦉', '⚡', '🛡️', '🧪', '🎨', '🧠'];

export interface BotSettingsFormState {
  name: string;
  avatar: string;
  avatarImage: string;
  description: string;
  enabled: boolean;
  harness: string;
  model: string;
  workspaceWritable: boolean;
  projectScope: string;
  accessPolicy: 'only_you' | 'all_threads' | 'mentioned_only';
  selectedSkills: string[];
  schedule: BotScheduleSettings;
  notifications: BotNotificationSettings;
  showAvatarPicker: boolean;
  showToolsDetail: boolean;
}

export type BotSettingsFormAction =
  | { type: 'reset_from_bot'; bot: EffectiveBotProfile }
  | { type: 'set_field'; patch: Partial<BotSettingsFormState> }
  | { type: 'set_harness'; harness: string }
  | { type: 'select_preset_avatar'; emoji: string }
  | { type: 'set_uploaded_avatar'; dataUrl: string }
  | { type: 'toggle_skill'; skillId: string }
  | { type: 'patch_schedule'; patch: Partial<BotScheduleSettings> }
  | { type: 'patch_notifications'; patch: Partial<BotNotificationSettings> }
  | { type: 'toggle_avatar_picker' }
  | { type: 'toggle_tools_detail' };

export function createInitialBotSettingsState(bot: EffectiveBotProfile): BotSettingsFormState {
  const harness = bot.mapping?.harness ?? 'claude';
  return {
    name: bot.name,
    avatar: bot.avatar ?? bot.name.slice(0, 2).toUpperCase(),
    avatarImage: bot.avatar_image ?? '',
    description: bot.description ?? '',
    enabled: bot.enabled,
    harness,
    model: bot.mapping?.model ?? HARNESS_MODELS[harness]?.[0] ?? 'claude-sonnet-4',
    workspaceWritable: bot.workspace_writable,
    projectScope: bot.project_scope ?? '',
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
  };
}

export function botSettingsFormReducer(
  state: BotSettingsFormState,
  action: BotSettingsFormAction,
): BotSettingsFormState {
  switch (action.type) {
    case 'reset_from_bot':
      return createInitialBotSettingsState(action.bot);
    case 'set_field':
      return { ...state, ...action.patch };
    case 'set_harness':
      return {
        ...state,
        harness: action.harness,
        model: HARNESS_MODELS[action.harness]?.[0] ?? 'default',
      };
    case 'select_preset_avatar':
      return { ...state, avatarImage: '', avatar: action.emoji };
    case 'set_uploaded_avatar':
      return { ...state, avatarImage: action.dataUrl, showAvatarPicker: false };
    case 'toggle_skill':
      return {
        ...state,
        selectedSkills: state.selectedSkills.includes(action.skillId)
          ? state.selectedSkills.filter((id) => id !== action.skillId)
          : [...state.selectedSkills, action.skillId],
      };
    case 'patch_schedule':
      return { ...state, schedule: { ...state.schedule, ...action.patch } };
    case 'patch_notifications':
      return { ...state, notifications: { ...state.notifications, ...action.patch } };
    case 'toggle_avatar_picker':
      return { ...state, showAvatarPicker: !state.showAvatarPicker };
    case 'toggle_tools_detail':
      return { ...state, showToolsDetail: !state.showToolsDetail };
    default:
      return state;
  }
}

export async function resizeImageToDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error('Failed to read image'));
    reader.onload = () => {
      const img = new Image();
      img.onload = () => {
        const size = 128;
        const canvas = document.createElement('canvas');
        canvas.width = size;
        canvas.height = size;
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          resolve(String(reader.result));
          return;
        }
        const scale = Math.max(size / img.width, size / img.height);
        const w = img.width * scale;
        const h = img.height * scale;
        ctx.drawImage(img, (size - w) / 2, (size - h) / 2, w, h);
        resolve(canvas.toDataURL('image/webp', 0.85));
      };
      img.onerror = () => resolve(String(reader.result));
      img.src = String(reader.result);
    };
    reader.readAsDataURL(file);
  });
}

export function buildUpsertBotPayload(bot: EffectiveBotProfile, state: BotSettingsFormState): UpsertBotPayload {
  return {
    name: state.name.trim() || bot.name,
    avatar: state.avatar.trim(),
    avatar_image: state.avatarImage,
    description: state.description.trim(),
    enabled: state.enabled,
    workspace_writable: state.workspaceWritable,
    project_scope: state.projectScope,
    access_policy: state.accessPolicy,
    skills: state.selectedSkills,
    schedule: state.schedule,
    notifications: state.notifications,
    harness_id: state.harness,
    provider_id: state.harness === 'opencode' ? 'google' : undefined,
    model_id: state.model,
  };
}

export function useBotSettingsForm(
  bot: EffectiveBotProfile,
  onSave: (botId: string, payload: UpsertBotPayload) => void,
) {
  const [state, dispatch] = useReducer(botSettingsFormReducer, bot, createInitialBotSettingsState);

  useEffect(() => {
    dispatch({ type: 'reset_from_bot', bot });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [bot.id]);

  const modelsForHarness = HARNESS_MODELS[state.harness] ?? [state.model];

  const handleSave = () => {
    onSave(bot.id, buildUpsertBotPayload(bot, state));
  };

  const handleUploadFile = async (file: File) => {
    try {
      const dataUrl = await resizeImageToDataURL(file);
      dispatch({ type: 'set_uploaded_avatar', dataUrl });
    } catch {
      // ignore unreadable image
    }
  };

  return {
    state,
    dispatch,
    modelsForHarness,
    handleSave,
    handleUploadFile,
  };
}
