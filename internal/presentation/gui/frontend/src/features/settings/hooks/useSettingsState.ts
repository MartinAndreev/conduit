import { useEffect, useReducer } from 'react';
import type { SettingsSectionId } from '@/shared/api/types';
import {
  applyAppearancePrefs,
  DEFAULT_APPEARANCE_PREFS,
  SETTINGS_PREFS_STORAGE_KEY,
  type CodeFontPreset,
  type UIFontPreset,
  type UIScalePreset,
} from '@/shared/lib/appearance';
import {
  CONDUIT_PREFS_CHANGED_EVENT,
  DEFAULT_DESKTOP_NOTIFICATION_PREFS,
  type DesktopNotifyWhen,
} from '@/shared/lib/desktopNotifications';
import {
  DEFAULT_LINK_CLICK_PREFS,
  type DefaultFileLinkAction,
  type DefaultWebLinkAction,
} from '@/shared/lib/linkActions';

export const BRANCH_PREFIX_OPTIONS = [
  'feature/',
  'feat/',
  'fix/',
  'bugfix/',
  'hotfix/',
  'chore/',
  'docs/',
  'refactor/',
  'test/',
  'perf/',
  'ci/',
  'build/',
  'style/',
  'release/',
] as const;

export type BranchPrefix = (typeof BRANCH_PREFIX_OPTIONS)[number];

export interface ConduitLocalPrefs {
  workspaceRoot: string;
  openInApp: 'vscode' | 'cursor' | 'zed' | 'goland' | 'terminal';
  autoSave: boolean;
  wordWrapDefault: boolean;
  defaultDiffMode: 'inline' | 'split';
  maxBotHops: number;
  defaultApprovalMode: 'ask_write' | 'ask_all' | 'auto_safe';
  pauseAllAutomations: boolean;
  missedRunPolicy: 'skip' | 'run_on_wake';
  requireRepoAutomationTrust: boolean;
  tailscaleEnabled: boolean;
  tailscaleTransport: 'tsnet' | 'tailscale0';
  terminalShell: 'zsh' | 'bash' | 'fish';
  terminalFontSize: number;
  sharedBotTerminal: boolean;
  branchPrefix: BranchPrefix;
  gitAutoFetch: boolean;
  compactDensity: boolean;
  uiScale: UIScalePreset;
  chatFontSize: number;
  codeFontSize: number;
  uiFontFamily: UIFontPreset;
  codeFontFamily: CodeFontPreset;
  notifyWhen: DesktopNotifyWhen;
  notifySound: boolean;
  notifyBotReplies: boolean;
  notifyApprovals: boolean;
  notifyBotDone: boolean;
  notifyCIFailed: boolean;
  notifyPlugins: boolean;
  defaultFileLinkAction: DefaultFileLinkAction;
  defaultWebLinkAction: DefaultWebLinkAction;
  usageRefreshSeconds: number;
}

export const DEFAULT_LOCAL_PREFS: ConduitLocalPrefs = {
  workspaceRoot: '~/Projects/conduit-workspaces',
  openInApp: 'vscode',
  autoSave: true,
  wordWrapDefault: true,
  defaultDiffMode: 'inline',
  maxBotHops: 4,
  defaultApprovalMode: 'ask_write',
  pauseAllAutomations: false,
  missedRunPolicy: 'skip',
  requireRepoAutomationTrust: true,
  tailscaleEnabled: false,
  tailscaleTransport: 'tsnet',
  terminalShell: 'zsh',
  terminalFontSize: 13,
  sharedBotTerminal: true,
  branchPrefix: 'feature/',
  gitAutoFetch: true,
  compactDensity: true,
  ...DEFAULT_APPEARANCE_PREFS,
  ...DEFAULT_DESKTOP_NOTIFICATION_PREFS,
  ...DEFAULT_LINK_CLICK_PREFS,
  usageRefreshSeconds: 60,
};

const PREFS_STORAGE_KEY = SETTINGS_PREFS_STORAGE_KEY;

function loadPrefs(): ConduitLocalPrefs {
  try {
    const raw = window.localStorage.getItem(PREFS_STORAGE_KEY);
    if (!raw) return DEFAULT_LOCAL_PREFS;
    const parsed = JSON.parse(raw) as Partial<ConduitLocalPrefs>;
    return { ...DEFAULT_LOCAL_PREFS, ...parsed };
  } catch {
    return DEFAULT_LOCAL_PREFS;
  }
}

export interface SettingsNavItem {
  id: SettingsSectionId;
  label: string;
  group: 'Core' | 'Agents' | 'Connections' | 'Workspace' | 'App' | 'Experimental';
  keywords: string;
  experimental?: boolean;
}

export const SETTINGS_NAV_ITEMS: SettingsNavItem[] = [
  { id: 'general', label: 'General', group: 'Core', keywords: 'language daemon version update workspaces editor diff open in links file browser hover popover' },
  { id: 'plugins', label: 'Plugins', group: 'Core', keywords: 'plugin.json lsp extensions providers' },
  { id: 'agents', label: 'Agents & Harnesses', group: 'Agents', keywords: 'claude codex opencode antigravity cli protocol' },
  { id: 'accounts', label: 'AI Provider Accounts', group: 'Agents', keywords: 'usage quota credits oauth keychain api limits' },
  { id: 'bots', label: 'Bots', group: 'Agents', keywords: 'assistant architect coder reviewer soul memory' },
  { id: 'orchestration', label: 'Orchestration', group: 'Agents', keywords: 'hops approvals loop guard permissions multi-agent' },
  { id: 'automations', label: 'Automations', group: 'Agents', keywords: 'schedule cron pause missed run trust' },
  { id: 'skills_mcp', label: 'Skills & MCP', group: 'Agents', keywords: 'mcp server tools skills catalog registry' },
  { id: 'integrations', label: 'Integrations', group: 'Connections', keywords: 'github gitlab linear jira clickup spec kit' },
  { id: 'remote', label: 'Remote Access', group: 'Connections', keywords: 'tailscale lan wifi cloudflare tunnel tsnet mobile pwa remote access' },
  { id: 'terminal', label: 'Terminal', group: 'Workspace', keywords: 'pty xterm shell zsh font shared bot' },
  { id: 'language_servers', label: 'Language Servers', group: 'Workspace', keywords: 'lsp gopls typescript pyright rust-analyzer clangd editor diagnostics' },
  { id: 'git_review', label: 'Git & Review', group: 'Workspace', keywords: 'worktree branch prefix merge pr fetch' },
  { id: 'appearance', label: 'Appearance', group: 'App', keywords: 'theme dark density font' },
  { id: 'notifications', label: 'Notifications', group: 'App', keywords: 'alerts approvals ci desktop sound' },
  { id: 'shortcuts', label: 'Keyboard Shortcuts', group: 'App', keywords: 'hotkeys keybindings cmd' },
  { id: 'privacy', label: 'Privacy & Security', group: 'App', keywords: 'keychain redaction trust local-first' },
  {
    id: 'storage',
    label: 'Storage & Retention',
    group: 'App',
    keywords: 'database sqlite retention purge cleanup vacuum table size disk event_journal',
  },
  {
    id: 'voice',
    label: 'Voice',
    group: 'Experimental',
    keywords: 'experimental voice speech stt tts whisper parakeet piper kokoro sherpa-onnx malgo microphone dictation speak',
    experimental: true,
  },
];

export interface SettingsState {
  activeSection: SettingsSectionId;
  selectedProjectId: string | null;
  searchQuery: string;
  prefs: ConduitLocalPrefs;
}

export type SettingsAction =
  | { type: 'select_section'; section: SettingsSectionId; projectId?: string | null }
  | { type: 'set_search'; query: string }
  | { type: 'update_pref'; patch: Partial<ConduitLocalPrefs> }
  | { type: 'reset_prefs' };

export function settingsReducer(state: SettingsState, action: SettingsAction): SettingsState {
  switch (action.type) {
    case 'select_section':
      return {
        ...state,
        activeSection: action.section,
        selectedProjectId: action.section === 'project' ? (action.projectId ?? state.selectedProjectId) : null,
      };
    case 'set_search':
      return { ...state, searchQuery: action.query };
    case 'update_pref':
      return { ...state, prefs: { ...state.prefs, ...action.patch } };
    case 'reset_prefs':
      return { ...state, prefs: DEFAULT_LOCAL_PREFS };
    default:
      return state;
  }
}

export function useSettingsState(initialSection?: SettingsSectionId) {
  const [state, dispatch] = useReducer(settingsReducer, undefined, () => ({
    activeSection: initialSection ?? 'general',
    selectedProjectId: null,
    searchQuery: '',
    prefs: typeof window !== 'undefined' ? loadPrefs() : DEFAULT_LOCAL_PREFS,
  }));

  useEffect(() => {
    if (initialSection) {
      dispatch({ type: 'select_section', section: initialSection });
    }
  }, [initialSection]);

  useEffect(() => {
    applyAppearancePrefs(state.prefs);
    try {
      window.localStorage.setItem(PREFS_STORAGE_KEY, JSON.stringify(state.prefs));
      window.dispatchEvent(new Event(CONDUIT_PREFS_CHANGED_EVENT));
    } catch {
      // Ignore storage errors in sandboxed/test contexts.
    }
  }, [state.prefs]);

  const query = state.searchQuery.trim().toLowerCase();
  const filteredNavItems = query
    ? SETTINGS_NAV_ITEMS.filter(
        (item) =>
          item.label.toLowerCase().includes(query) ||
          item.group.toLowerCase().includes(query) ||
          item.keywords.toLowerCase().includes(query),
      )
    : SETTINGS_NAV_ITEMS;

  return { state, dispatch, filteredNavItems };
}
