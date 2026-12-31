import { useState } from 'react';
import {
  ArrowLeft,
  Bell,
  BookOpen,
  Bot,
  CalendarClock,
  CheckCircle2,
  Code2,
  Cpu,
  Database,
  FolderGit2,
  GitBranch,
  Globe,
  Home,
  KeyRound,
  Keyboard,
  ListFilter,
  Lock,
  Mic,
  Network,
  Palette,
  Plug,
  Puzzle,
  RefreshCw,
  Search,
  ShieldCheck,
  Terminal,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { RefreshIcon } from '@/shared/ui/refresh-icon';
import { pushErrorToast } from '@/shared/ui/toast';
import { useRefresh } from '@/shared/lib/useRefresh';
import { Switch } from '@/shared/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { useWindowVersion, versionLine } from '@/features/daemon';
import { HarnessGlyph } from '@/features/usage';
import { PluginsPlatformPanel } from '@/features/plugins';
import { RemoteAccessPanel } from '@/features/remote';
import { UpdatesSection } from '@/features/updates';
import { VoiceSettingsPanel } from '@/features/voice';
import { LanguageServersPanel } from './LanguageServersPanel';
import { GroupChatDefaultsSection } from './GroupChatDefaultsSection';
import { StorageRetentionPanel } from './StorageRetentionPanel';
import {
  BRANCH_PREFIX_OPTIONS,
  SETTINGS_NAV_ITEMS,
  useSettingsState,
  type ConduitLocalPrefs,
} from '@/features/settings';
import { t } from '@/shared/lib/i18n';
import { cn, formatTokens } from '@/shared/lib/utils';
import {
  allowDesktopNotifications,
  dispatchDesktopNotification,
  type DesktopNotifyWhen,
} from '@/shared/lib/desktopNotifications';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  CatalogEntryDTO,
  EffectiveBotProfile,
  HarnessCatalogItemDTO,
  HarnessQuotaViewDTO,
  HealthStatus,
  Locale,
  RailSection,
  SettingsSectionId,
  SkillDTO,
  StartupState,
  WSConnectionState,
} from '@/shared/api/types';

export interface SettingsViewProps {
  locale: Locale;
  onChangeLocale: (locale: Locale) => void;
  health: HealthStatus | null;
  startup: StartupState | null;
  bots: EffectiveBotProfile[];
  projects?: CatalogEntryDTO[];
  skills?: SkillDTO[];
  harnessesCatalog?: HarnessCatalogItemDTO[];
  quota?: HarnessQuotaViewDTO | null;
  wsState: WSConnectionState;
  wsCursor: number;
  daemonTransport?: DaemonTransport | null;
  updatesTransport?: DaemonTransport | null;
  initialSection?: SettingsSectionId;
  onReconnectWS?: () => void;
  onRefreshQuota?: () => unknown;
  onBackToApp?: () => void;
  onNavigateRail?: (section: RailSection) => void;
  onOpenBotsDirectory?: () => void;
}

const SECTION_ICON: Record<SettingsSectionId, typeof Home> = {
  general: Home,
  plugins: Puzzle,
  agents: Cpu,
  accounts: KeyRound,
  bots: Bot,
  orchestration: Network,
  automations: CalendarClock,
  skills_mcp: BookOpen,
  integrations: Plug,
  remote: Globe,
  terminal: Terminal,
  language_servers: Code2,
  git_review: GitBranch,
  appearance: Palette,
  notifications: Bell,
  shortcuts: Keyboard,
  privacy: ShieldCheck,
  storage: Database,
  voice: Mic,
  project: FolderGit2,
};

const GROUPS: Array<'Core' | 'Agents' | 'Connections' | 'Workspace' | 'App' | 'Experimental'> = [
  'Core',
  'Agents',
  'Connections',
  'Workspace',
  'App',
  'Experimental',
];

const KEYBOARD_SHORTCUTS = [
  { keys: '⌘ ,', action: 'Open Settings' },
  { keys: '⌘ \\', action: 'Toggle Split View (Chat + Editor)' },
  { keys: '⌘ B', action: 'Toggle Left Sidebar' },
  { keys: '@', action: 'Mention a Bot or Group in Composer' },
  { keys: '/', action: 'Open Slash Commands in Composer' },
  { keys: '↑ / ↓ / Enter', action: 'Navigate & Select Composer Popover Item' },
  { keys: 'Esc', action: 'Close Active Popover / Modal / Settings' },
];

function SettingRow({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-start gap-2.5 px-3.5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4 sm:px-4">
      <div className="min-w-0">
        <div className="text-xs font-medium text-foreground">{title}</div>
        {description && <div className="mt-0.5 text-[11px] text-muted-foreground">{description}</div>}
      </div>
      <div className="shrink-0 max-w-full">{children}</div>
    </div>
  );
}

export function SettingsView({
  locale,
  onChangeLocale,
  health,
  startup,
  bots,
  projects = [],
  skills = [],
  harnessesCatalog = [],
  quota = null,
  wsState,
  wsCursor,
  daemonTransport = null,
  updatesTransport = null,
  initialSection,
  onReconnectWS,
  onRefreshQuota,
  onBackToApp,
  onNavigateRail,
  onOpenBotsDirectory,
}: SettingsViewProps) {
  const { state, dispatch, filteredNavItems } = useSettingsState(initialSection);
  const { activeSection, selectedProjectId, searchQuery, prefs } = state;
  const { state: usageRefresh, refresh: refreshUsage } = useRefresh(
    () => onRefreshQuota?.(),
    (error) => pushErrorToast(error, 'Could not refresh the usage'),
  );
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const version = versionLine(useWindowVersion(), health?.version);

  const observations = startup?.snapshot.observations ?? [];
  const activeProject = projects.find((p) => p.project.id === selectedProjectId) ?? projects[0] ?? null;

  const setPref = (patch: Partial<ConduitLocalPrefs>) => dispatch({ type: 'update_pref', patch });

  const activeNavMeta = SETTINGS_NAV_ITEMS.find((i) => i.id === activeSection);
  const sectionTitle =
    activeSection === 'project'
      ? activeProject?.project.name || 'Project Settings'
      : activeNavMeta?.label || 'General';

  return (
    <div className="relative flex h-full min-h-0 w-full bg-background overflow-hidden">
      {/* Left Settings Sidebar (desktop inline; mobile full-width overlay when opened) */}
      <aside
        className={cn(
          'flex h-full shrink-0 flex-col border-r border-border bg-rail/95 select-none',
          mobileNavOpen
            ? 'absolute inset-0 z-20 w-full md:static md:w-60'
            : 'hidden md:flex md:w-60',
        )}
      >
        <div className="px-3 pt-3 pb-2 space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            {onBackToApp ? (
              <button
                type="button"
                onClick={onBackToApp}
                className="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground cursor-pointer transition-colors"
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                <span>Back to app</span>
              </button>
            ) : (
              <span className="text-xs font-semibold text-foreground">Settings</span>
            )}
            {mobileNavOpen && (
              <button
                type="button"
                onClick={() => setMobileNavOpen(false)}
                aria-label="Close settings sections"
                className="md:hidden rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            )}
          </div>

          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
            <input
              value={searchQuery}
              onChange={(e) => dispatch({ type: 'set_search', query: e.target.value })}
              placeholder="Search settings"
              aria-label="Search settings"
              className="h-8 w-full rounded-md border border-input bg-background/80 pl-8 pr-7 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_search', query: '' })}
                aria-label="Clear settings search"
                className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground cursor-pointer"
              >
                <X className="h-3 w-3" />
              </button>
            )}
          </div>
        </div>

        <nav aria-label="Settings sections" className="flex-1 overflow-y-auto px-2 py-1 space-y-3.5">
          {GROUPS.map((group) => {
            const items = filteredNavItems.filter((item) => item.group === group);
            if (items.length === 0) return null;
            return (
              <div key={group} className="space-y-0.5">
                {group !== 'Core' && (
                  <div className="px-2 pb-1 text-[10.5px] font-medium text-muted-foreground/80">
                    {group}
                  </div>
                )}
                {items.map((item) => {
                  const Icon = SECTION_ICON[item.id];
                  const active = activeSection === item.id;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => {
                        dispatch({ type: 'select_section', section: item.id });
                        setMobileNavOpen(false);
                      }}
                      className={cn(
                        'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-xs transition-colors cursor-pointer',
                        active
                          ? 'bg-accent text-foreground font-medium'
                          : 'text-muted-foreground hover:bg-accent/55 hover:text-foreground',
                      )}
                    >
                      <Icon className="h-3.5 w-3.5 shrink-0" />
                      <span className="truncate">{item.label}</span>
                      {item.experimental && (
                        <Badge variant="warning" className="ml-auto px-1 py-0 text-[9px]">
                          Exp
                        </Badge>
                      )}
                    </button>
                  );
                })}
              </div>
            );
          })}

          {projects.length > 0 && !searchQuery && (
            <div className="space-y-0.5 pt-1">
              <div className="px-2 pb-1 text-[10.5px] font-medium text-muted-foreground/80">Projects</div>
              {projects.map((proj) => {
                const active = activeSection === 'project' && activeProject?.project.id === proj.project.id;
                return (
                  <button
                    key={proj.project.id}
                    type="button"
                    onClick={() => {
                      dispatch({ type: 'select_section', section: 'project', projectId: proj.project.id });
                      setMobileNavOpen(false);
                    }}
                    className={cn(
                      'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-xs transition-colors cursor-pointer',
                      active
                        ? 'bg-accent text-foreground font-medium'
                        : 'text-muted-foreground hover:bg-accent/55 hover:text-foreground',
                    )}
                  >
                    <FolderGit2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                    <span className="truncate">{proj.project.name}</span>
                  </button>
                );
              })}
            </div>
          )}
        </nav>

        {/* Bottom Settings Shortcuts (Orca footer style) */}
        <div className="border-t border-border/80 px-2 py-2 space-y-0.5">
          <button
            type="button"
            onClick={() => dispatch({ type: 'select_section', section: 'accounts' })}
            className="flex w-full items-center justify-between rounded-md px-2 py-1.5 text-xs text-muted-foreground hover:bg-accent/55 hover:text-foreground cursor-pointer"
          >
            <span className="inline-flex items-center gap-2">
              <KeyRound className="h-3.5 w-3.5" />
              <span>Usage & accounts</span>
            </span>
          </button>
          <button
            type="button"
            onClick={() =>
              dispatch({
                type: 'select_section',
                section: 'project',
                projectId: projects[0]?.project.id ?? null,
              })
            }
            className="flex w-full items-center justify-between rounded-md px-2 py-1.5 text-xs text-muted-foreground hover:bg-accent/55 hover:text-foreground cursor-pointer"
          >
            <span className="inline-flex items-center gap-2">
              <FolderGit2 className="h-3.5 w-3.5" />
              <span>Project Settings</span>
            </span>
            <span className="font-mono text-[10.5px] text-muted-foreground">{projects.length}</span>
          </button>
        </div>
      </aside>

      {/* Right Settings Content */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <header className="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border bg-panel/40 px-3 sm:px-5">
          <div className="flex items-center gap-2 min-w-0 text-xs">
            <Button
              size="sm"
              variant="outline"
              onClick={() => setMobileNavOpen(true)}
              aria-label="Open settings sections"
              className="md:hidden h-7 gap-1 px-2 text-[11px] shrink-0"
            >
              <ListFilter className="h-3.5 w-3.5" />
              <span>Sections</span>
            </Button>
            <span className="hidden sm:inline text-muted-foreground">Settings</span>
            <span className="hidden sm:inline text-muted-foreground/60">›</span>
            <span className="font-medium text-foreground truncate">{sectionTitle}</span>
          </div>
          {onBackToApp && (
            <button
              type="button"
              onClick={onBackToApp}
              aria-label="Close settings"
              className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer shrink-0"
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </header>

        <div className="flex-1 overflow-y-auto px-3.5 py-4 sm:px-6 sm:py-5">
          <div className="mx-auto max-w-2xl space-y-6">
            <div>
              <h1 className="text-lg font-semibold text-foreground">{sectionTitle}</h1>
            </div>

            {/* ── GENERAL ── */}
            {activeSection === 'general' && (
              <>
                <section className="space-y-2">
                  <h2 className="text-xs font-medium text-muted-foreground">Daemon & Language</h2>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow
                      title="Local Go Daemon"
                      description={`${version ? `${version} · ` : ''}Instance ${health?.instance_id || 'local'} · PID ${health?.pid ?? '—'} · Event cursor #${wsCursor}`}
                    >
                      <div className="flex items-center gap-2">
                        <Badge variant={wsState === 'connected' ? 'success' : 'warning'}>{wsState}</Badge>
                        {onReconnectWS && (
                          <Button size="sm" variant="outline" onClick={onReconnectWS}>
                            <RefreshCw className="h-3 w-3" />
                            <span>Reconnect</span>
                          </Button>
                        )}
                      </div>
                    </SettingRow>
                    <SettingRow
                      title="Presentation Language"
                      description="Interface language for the Conduit desktop workbench"
                    >
                      <div className="inline-flex rounded-md border border-border bg-background/80 p-0.5 text-xs">
                        {(['en', 'bg'] as const).map((lang) => (
                          <button
                            key={lang}
                            type="button"
                            onClick={() => onChangeLocale(lang)}
                            className={cn(
                              'rounded px-2.5 py-1 text-xs font-medium cursor-pointer transition-colors',
                              locale === lang
                                ? 'bg-accent text-foreground'
                                : 'text-muted-foreground hover:text-foreground',
                            )}
                          >
                            {lang === 'en' ? 'English' : 'Български'}
                          </button>
                        ))}
                      </div>
                    </SettingRow>
                  </div>
                </section>

                {updatesTransport && <UpdatesSection transport={updatesTransport} locale={locale} />}

                {daemonTransport && (
                  <GroupChatDefaultsSection transport={daemonTransport} bots={bots} locale={locale} />
                )}

                <section className="space-y-2">
                  <h2 className="text-xs font-medium text-muted-foreground">Workspaces</h2>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow
                      title="Workspace & worktrees folder"
                      description={prefs.workspaceRoot}
                    >
                      <Badge variant="outline" className="font-mono text-[10.5px]">Folder per project</Badge>
                    </SettingRow>
                    <SettingRow
                      title="Open in"
                      description="Default external app used from a worktree's Open in action"
                    >
                      <Select
                        value={prefs.openInApp}
                        onValueChange={(v) => setPref({ openInApp: v as ConduitLocalPrefs['openInApp'] })}
                      >
                        <SelectTrigger className="w-36 h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="vscode">VS Code</SelectItem>
                          <SelectItem value="cursor">Cursor</SelectItem>
                          <SelectItem value="zed">Zed</SelectItem>
                          <SelectItem value="goland">GoLand</SelectItem>
                          <SelectItem value="terminal">Terminal</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>
                  </div>
                </section>

                <section className="space-y-2">
                  <h2 className="text-xs font-medium text-muted-foreground">Editor & Diffs</h2>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow
                      title="Auto save"
                      description="Save file edits automatically after a short pause"
                    >
                      <Switch
                        checked={prefs.autoSave}
                        onCheckedChange={(v) => setPref({ autoSave: v })}
                        aria-label="Auto save"
                      />
                    </SettingRow>
                    <SettingRow
                      title="Word wrap by default"
                      description="Wrap long lines in Source and Diff viewers without horizontal scrolling"
                    >
                      <Switch
                        checked={prefs.wordWrapDefault}
                        onCheckedChange={(v) => setPref({ wordWrapDefault: v })}
                        aria-label="Word wrap by default"
                      />
                    </SettingRow>
                    <SettingRow
                      title="Default diff view"
                      description="Choose inline or side-by-side layout when inspecting changes"
                    >
                      <Select
                        value={prefs.defaultDiffMode}
                        onValueChange={(v) => setPref({ defaultDiffMode: v as 'inline' | 'split' })}
                      >
                        <SelectTrigger className="w-36 h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="inline">Inline diffs</SelectItem>
                          <SelectItem value="split">Split diffs</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>
                  </div>
                </section>

                <section className="space-y-2">
                  <h2 className="text-xs font-medium text-muted-foreground">Chat & Note Links</h2>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow
                      title="Default file link click"
                      description="Action for clicking file:// links in chat and notes (⌘ Click always opens Editor, ⇧⌘ Click opens default app)"
                    >
                      <Select
                        value={prefs.defaultFileLinkAction}
                        onValueChange={(v) =>
                          setPref({ defaultFileLinkAction: v as ConduitLocalPrefs['defaultFileLinkAction'] })
                        }
                      >
                        <SelectTrigger className="w-48 h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="editor">Conduit Editor</SelectItem>
                          <SelectItem value="default_app">System default app</SelectItem>
                          <SelectItem value="reveal">Reveal in Finder</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>
                    <SettingRow
                      title="Default web link click"
                      description="Action for clicking http(s):// links in chat and notes (⌘ Click opens System Browser, ⇧⌘ Click opens Conduit Browser)"
                    >
                      <Select
                        value={prefs.defaultWebLinkAction}
                        onValueChange={(v) =>
                          setPref({ defaultWebLinkAction: v as ConduitLocalPrefs['defaultWebLinkAction'] })
                        }
                      >
                        <SelectTrigger className="w-48 h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="system_browser">System Browser</SelectItem>
                          <SelectItem value="conduit_browser">Conduit Browser</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>
                  </div>
                </section>
              </>
            )}

            {/* ── AGENTS & HARNESSES ── */}
            {activeSection === 'agents' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">
                  Detected Local Harnesses ({harnessesCatalog.length || observations.length})
                </h2>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  {(harnessesCatalog.length > 0
                    ? harnessesCatalog
                    : observations.map((obs) => ({
                        id: obs.harness,
                        label: obs.harness,
                        installed: obs.kind === 'available',
                        executable_path: obs.path || obs.version,
                        supports_read_only: false,
                        permission_modes: [],
                        models: [],
                      }))
                  ).map((h) => (
                    <div key={h.id} className="flex items-center justify-between gap-4 px-4 py-3">
                      <div className="flex items-center gap-3 min-w-0">
                        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-background/80">
                          <HarnessGlyph harnessId={h.id} className="h-4 w-4" />
                        </span>
                        <div className="min-w-0">
                          <div className="flex items-center gap-2 text-xs font-semibold capitalize">
                            <span>{h.label}</span>
                            <Badge variant={h.installed ? 'success' : 'secondary'}>
                              <CheckCircle2 className="h-2.5 w-2.5" />
                              {h.installed ? 'Installed' : 'Not found'}
                            </Badge>
                          </div>
                          <div className="mt-0.5 font-mono text-[10.5px] text-muted-foreground truncate">
                            {h.executable_path || 'Not on PATH'} · {h.models.length} models ·{' '}
                            {h.permission_modes.length} permission modes
                          </div>
                        </div>
                      </div>
                      <Badge variant="outline" className="text-[10px] shrink-0 whitespace-nowrap">
                        {h.supports_read_only ? 'Read-only + Write' : 'Write / Approval'}
                      </Badge>
                    </div>
                  ))}
                </div>
              </section>
            )}

            {/* ── AI PROVIDER ACCOUNTS & USAGE ── */}
            {activeSection === 'accounts' && (
              <>
                <section className="space-y-2">
                  <div className="flex items-center justify-between">
                    <h2 className="text-xs font-medium text-muted-foreground">Usage Telemetry & Provider Accounts</h2>
                    {onRefreshQuota && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => void refreshUsage()}
                        aria-busy={usageRefresh === 'running'}
                      >
                        <RefreshIcon state={usageRefresh} className="h-3 w-3" />
                        <span>Refresh usage</span>
                      </Button>
                    )}
                  </div>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    {(quota?.summaries ?? []).map((item) => {
                      const totalTok = item.input_tokens + item.output_tokens;
                      return (
                        <div key={item.harness_id} className="flex items-center justify-between gap-4 px-4 py-3">
                          <div className="flex items-center gap-3 min-w-0">
                            <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border bg-background/80">
                              <HarnessGlyph harnessId={item.harness_id} className="h-4 w-4" />
                            </span>
                            <div className="min-w-0">
                              <div className="flex items-center gap-2 text-xs font-semibold capitalize">
                                <span>{item.harness_id}</span>
                                {item.plan_type && <Badge variant="secondary">{item.plan_type}</Badge>}
                                <Badge variant="outline" className="text-[10px]">
                                  {item.source === 'local_cli' ? 'Local CLI' : 'Conduit'}
                                </Badge>
                              </div>
                              <div className="mt-0.5 font-mono text-[10.5px] text-muted-foreground">
                                {typeof item.used_percent === 'number'
                                  ? `${Math.round(item.used_percent)}% window used`
                                  : `${formatTokens(totalTok)} tokens · ${item.event_count} turns`}
                                {typeof item.credits_balance === 'number' &&
                                  ` · $${item.credits_balance.toFixed(2)} credits`}
                              </div>
                            </div>
                          </div>
                          <Badge variant={typeof item.used_percent === 'number' ? 'success' : 'secondary'}>
                            {typeof item.used_percent === 'number' ? 'Live % active' : 'Keychain OAuth pending'}
                          </Badge>
                        </div>
                      );
                    })}
                  </div>
                </section>

                <section className="space-y-2">
                  <h2 className="text-xs font-medium text-muted-foreground">Polling & Storage</h2>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow
                      title="Usage refresh interval"
                      description="How often Conduit refreshes local CLI and provider quota snapshots"
                    >
                      <Select
                        value={String(prefs.usageRefreshSeconds)}
                        onValueChange={(v) => setPref({ usageRefreshSeconds: Number(v) })}
                      >
                        <SelectTrigger className="w-32 h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="30">Every 30s</SelectItem>
                          <SelectItem value="60">Every 1m</SelectItem>
                          <SelectItem value="300">Every 5m</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>
                    <SettingRow
                      title="Credential storage"
                      description="Provider tokens are stored exclusively in OS Keychain — never in Turso or plaintext JSON"
                    >
                      <Badge variant="success" className="gap-1">
                        <Lock className="h-3 w-3" /> OS Keychain
                      </Badge>
                    </SettingRow>
                  </div>
                </section>
              </>
            )}

            {/* ── BOTS ── */}
            {activeSection === 'bots' && (
              <section className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-xs font-medium text-muted-foreground">
                    Bot → Harness Mappings ({bots.length})
                  </h2>
                  {onOpenBotsDirectory && (
                    <Button size="sm" variant="default" onClick={onOpenBotsDirectory}>
                      <Bot className="h-3.5 w-3.5" />
                      <span>Open Bots Directory</span>
                    </Button>
                  )}
                </div>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  {bots.map((bot) => {
                    const harness = bot.mapping?.Target?.HarnessID || bot.mapping?.harness || 'unmapped';
                    const model = bot.mapping?.Target?.ModelID || bot.mapping?.model || 'default';
                    const variant = bot.mapping?.Target?.Variant;
                    return (
                      <div key={bot.id} className="flex items-center justify-between px-4 py-2.5 text-xs">
                        <div className="flex items-center gap-2 min-w-0">
                          <span className="font-mono text-violet-300">{bot.handle}</span>
                          <span className="text-foreground/90 truncate">{bot.name}</span>
                          {!bot.enabled && <Badge variant="secondary">Disabled</Badge>}
                        </div>
                        <div className="flex items-center gap-1.5 font-mono text-[11px] shrink-0">
                          <Badge variant="outline">{harness}</Badge>
                          <span className="text-muted-foreground max-w-[180px] truncate">{model}</span>
                          {variant && <Badge variant="secondary">{variant}</Badge>}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </section>
            )}

            {/* ── ORCHESTRATION ── */}
            {activeSection === 'orchestration' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Multi-Agent Guardrails (Spec 010 / 016)</h2>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow
                    title="Max bot-to-bot hops"
                    description="Prevents runaway agent chains in group chat threads"
                  >
                    <Select
                      value={String(prefs.maxBotHops)}
                      onValueChange={(v) => setPref({ maxBotHops: Number(v) })}
                    >
                      <SelectTrigger className="w-28 h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="2">2 hops</SelectItem>
                        <SelectItem value="4">4 hops</SelectItem>
                        <SelectItem value="6">6 hops</SelectItem>
                        <SelectItem value="10">10 hops</SelectItem>
                      </SelectContent>
                    </Select>
                  </SettingRow>
                  <SettingRow
                    title="Default approval policy"
                    description="Controls when bot tool actions require 1-click Approve cards"
                  >
                    <Select
                      value={prefs.defaultApprovalMode}
                      onValueChange={(v) =>
                        setPref({ defaultApprovalMode: v as ConduitLocalPrefs['defaultApprovalMode'] })
                      }
                    >
                      <SelectTrigger className="w-48 h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="ask_write">Ask before writes & external</SelectItem>
                        <SelectItem value="ask_all">Ask before every tool call</SelectItem>
                        <SelectItem value="auto_safe">Auto-allow workspace edits</SelectItem>
                      </SelectContent>
                    </Select>
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── AUTOMATIONS ── */}
            {activeSection === 'automations' && (
              <section className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-xs font-medium text-muted-foreground">Scheduler & Triggers (Spec 021)</h2>
                  {onNavigateRail && (
                    <Button size="sm" variant="outline" onClick={() => onNavigateRail('automations')}>
                      <CalendarClock className="h-3.5 w-3.5" />
                      <span>Open Automations</span>
                    </Button>
                  )}
                </div>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow
                    title="Pause all automations"
                    description="Global kill switch that immediately halts scheduled and event-driven triggers"
                  >
                    <Switch
                      checked={prefs.pauseAllAutomations}
                      onCheckedChange={(v) => setPref({ pauseAllAutomations: v })}
                      aria-label="Pause all automations"
                    />
                  </SettingRow>
                  <SettingRow
                    title="Missed run policy (after sleep)"
                    description="Default behavior when a scheduled digest was missed while Mac was asleep"
                  >
                    <Select
                      value={prefs.missedRunPolicy}
                      onValueChange={(v) => setPref({ missedRunPolicy: v as 'skip' | 'run_on_wake' })}
                    >
                      <SelectTrigger className="w-40 h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="skip">Skip missed runs</SelectItem>
                        <SelectItem value="run_on_wake">Run once on wake</SelectItem>
                      </SelectContent>
                    </Select>
                  </SettingRow>
                  <SettingRow
                    title="Require trust approval for repo .conduit/ automations"
                    description="Cloned repository automations stay disabled until explicitly trusted"
                  >
                    <Switch
                      checked={prefs.requireRepoAutomationTrust}
                      onCheckedChange={(v) => setPref({ requireRepoAutomationTrust: v })}
                      aria-label="Require repo automation trust"
                    />
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── SKILLS & MCP ── */}
            {activeSection === 'skills_mcp' && (
              <section className="space-y-3">
                <div className="flex items-center justify-between">
                  <h2 className="text-xs font-medium text-muted-foreground">Conduit MCP & Skills (Spec 015)</h2>
                  {onNavigateRail && (
                    <Button size="sm" variant="outline" onClick={() => onNavigateRail('skills')}>
                      <BookOpen className="h-3.5 w-3.5" />
                      <span>Open Skills Catalog</span>
                    </Button>
                  )}
                </div>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow
                    title="Conduit MCP Server"
                    description="Exposes threads, notes, memory, and shared terminals to local harnesses"
                  >
                    <Badge variant="success">Enabled (daemon)</Badge>
                  </SettingRow>
                  <SettingRow
                    title="Discovered skills"
                    description="Loaded from ~/.agents/skills, ~/.claude/skills, and active project repositories"
                  >
                    <Badge variant="secondary" className="font-mono">{skills.length} skills</Badge>
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── PLUGINS & INTEGRATIONS ── */}
            {(activeSection === 'plugins' || activeSection === 'integrations') && (
              <PluginsPlatformPanel
                transport={daemonTransport}
                locale={locale}
                mode={activeSection}
                workspaceRoot={activeProject?.project.canonical_path}
                onOpenTasksHub={onNavigateRail ? () => onNavigateRail('kanban') : undefined}
              />
            )}

            {/* ── REMOTE / TAILSCALE PWA ── */}
            {activeSection === 'remote' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Tailscale Mobile PWA (Spec 021)</h2>
                <RemoteAccessPanel transport={daemonTransport} embeddedInSettings />
              </section>
            )}

            {/* ── TERMINAL ── */}
            {activeSection === 'terminal' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Shared PTY Terminal (Spec 018)</h2>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow title="Default shell" description="Shell launched inside per-worktree terminal tabs">
                    <Select
                      value={prefs.terminalShell}
                      onValueChange={(v) => setPref({ terminalShell: v as ConduitLocalPrefs['terminalShell'] })}
                    >
                      <SelectTrigger className="w-28 h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="zsh">zsh</SelectItem>
                        <SelectItem value="bash">bash</SelectItem>
                        <SelectItem value="fish">fish</SelectItem>
                      </SelectContent>
                    </Select>
                  </SettingRow>
                  <SettingRow
                    title="Shared bot mode"
                    description="Allow authorized bots to read terminal output and run commands alongside you"
                  >
                    <Switch
                      checked={prefs.sharedBotTerminal}
                      onCheckedChange={(v) => setPref({ sharedBotTerminal: v })}
                      aria-label="Shared bot mode"
                    />
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── GIT & REVIEW ── */}
            {activeSection === 'git_review' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Worktrees & PR Safety (Spec 017 / 020)</h2>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow title="Default branch prefix" description="Applied when creating new thread worktrees">
                    <Select
                      value={prefs.branchPrefix}
                      onValueChange={(v) => setPref({ branchPrefix: v as ConduitLocalPrefs['branchPrefix'] })}
                    >
                      <SelectTrigger className="w-36 h-8 text-xs font-mono">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {BRANCH_PREFIX_OPTIONS.map((prefix) => (
                          <SelectItem key={prefix} value={prefix} className="font-mono">
                            {prefix}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </SettingRow>
                  <SettingRow
                    title="Background git fetch"
                    description="Periodically refresh remote PR status and ahead/behind counts"
                  >
                    <Switch
                      checked={prefs.gitAutoFetch}
                      onCheckedChange={(v) => setPref({ gitAutoFetch: v })}
                      aria-label="Background git fetch"
                    />
                  </SettingRow>
                  <SettingRow
                    title="Human-only PR Merge"
                    description="Hard invariant: neither bots nor automations can ever merge pull requests"
                  >
                    <Badge variant="success" className="gap-1">
                      <Lock className="h-3 w-3" /> Enforced
                    </Badge>
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── APPEARANCE ── */}
            {activeSection === 'appearance' && (
              <div className="space-y-5">
                <section className="space-y-2">
                  <h2 className="text-xs font-medium text-muted-foreground">Theme & Density</h2>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow title="Color theme" description="Conduit ships with the high-contrast Orca-inspired dark palette">
                      <Badge variant="secondary">Dark (Default)</Badge>
                    </SettingRow>
                    <SettingRow
                      title="Interface scale"
                      description="Scales text and controls across the workbench"
                    >
                      <div className="inline-flex rounded-md border border-border bg-background/70 p-0.5">
                        {(
                          [
                            ['compact', 'Compact'],
                            ['default', 'Default'],
                            ['comfortable', 'Comfortable'],
                            ['large', 'Large'],
                          ] as const
                        ).map(([id, label]) => (
                          <button
                            key={id}
                            type="button"
                            onClick={() => setPref({ uiScale: id })}
                            className={cn(
                              'rounded px-2.5 py-1 text-[11px] font-medium transition-colors cursor-pointer',
                              prefs.uiScale === id
                                ? 'bg-primary text-primary-foreground'
                                : 'text-muted-foreground hover:text-foreground',
                            )}
                          >
                            {label}
                          </button>
                        ))}
                      </div>
                    </SettingRow>
                    <SettingRow
                      title="Compact workbench density"
                      description="Tighter list rows and rail spacing for multi-project navigation"
                    >
                      <Switch
                        checked={prefs.compactDensity}
                        onCheckedChange={(v) => setPref({ compactDensity: v })}
                        aria-label="Compact density"
                      />
                    </SettingRow>
                  </div>
                </section>

                <section className="space-y-2">
                  <div className="flex items-center justify-between">
                    <h2 className="text-xs font-medium text-muted-foreground">Typography & Fonts</h2>
                    <button
                      type="button"
                      onClick={() =>
                        setPref({
                          uiScale: 'default',
                          chatFontSize: 14,
                          codeFontSize: 12.5,
                          uiFontFamily: 'system',
                          codeFontFamily: 'sf-mono',
                        })
                      }
                      className="text-[11px] text-muted-foreground hover:text-foreground cursor-pointer transition-colors"
                    >
                      Reset defaults
                    </button>
                  </div>
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow
                      title="Chat & composer font size"
                      description="Font size for chat messages, replies, and message input"
                    >
                      <div className="flex items-center gap-2.5">
                        <input
                          type="range"
                          min={12}
                          max={18}
                          step={0.5}
                          value={prefs.chatFontSize}
                          onChange={(e) => setPref({ chatFontSize: Number(e.target.value) })}
                          aria-label="Chat font size"
                          className="w-28 accent-violet-500 cursor-pointer"
                        />
                        <span className="w-11 text-right font-mono text-[11px] text-foreground">
                          {prefs.chatFontSize}px
                        </span>
                      </div>
                    </SettingRow>

                    <SettingRow
                      title="Code & inline monospace size"
                      description="Font size for code blocks, inline code, and tool logs in chat"
                    >
                      <div className="flex items-center gap-2.5">
                        <input
                          type="range"
                          min={11}
                          max={16}
                          step={0.5}
                          value={prefs.codeFontSize}
                          onChange={(e) => setPref({ codeFontSize: Number(e.target.value) })}
                          aria-label="Code font size"
                          className="w-28 accent-violet-500 cursor-pointer"
                        />
                        <span className="w-11 text-right font-mono text-[11px] text-foreground">
                          {prefs.codeFontSize}px
                        </span>
                      </div>
                    </SettingRow>

                    <SettingRow
                      title="UI font family"
                      description="Primary typeface for chat prose, sidebar, and panels"
                    >
                      <Select
                        value={prefs.uiFontFamily}
                        onValueChange={(v) => setPref({ uiFontFamily: v as ConduitLocalPrefs['uiFontFamily'] })}
                      >
                        <SelectTrigger className="w-48 h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="system">System (SF Pro / Segoe UI)</SelectItem>
                          <SelectItem value="inter">Inter</SelectItem>
                          <SelectItem value="humanist">Avenir Next / Humanist</SelectItem>
                          <SelectItem value="rounded">SF Pro Rounded</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>

                    <SettingRow
                      title="Code font family"
                      description="Monospace typeface for code blocks, diffs, and paths"
                    >
                      <Select
                        value={prefs.codeFontFamily}
                        onValueChange={(v) => setPref({ codeFontFamily: v as ConduitLocalPrefs['codeFontFamily'] })}
                      >
                        <SelectTrigger className="w-48 h-8 text-xs font-mono">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="sf-mono">SF Mono</SelectItem>
                          <SelectItem value="jetbrains">JetBrains Mono</SelectItem>
                          <SelectItem value="fira">Fira Code</SelectItem>
                          <SelectItem value="system-mono">System Monospace</SelectItem>
                        </SelectContent>
                      </Select>
                    </SettingRow>
                  </div>

                  {/* Live Typography Preview */}
                  <div className="rounded-xl border border-border/80 bg-panel/60 p-3.5 space-y-1.5">
                    <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                      Live Chat Preview
                    </div>
                    <p
                      className="leading-relaxed text-foreground/95"
                      style={{ fontSize: 'var(--conduit-chat-font-size, 14px)' }}
                    >
                      <span className="rounded bg-primary/20 px-1 py-0.5 font-mono text-violet-200" style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}>
                        @architect
                      </span>{' '}
                      Провери промените в{' '}
                      <code
                        className="rounded bg-background/80 border border-border/60 px-1 py-0.5 font-mono text-violet-200"
                        style={{ fontSize: 'var(--conduit-code-font-size, 12.5px)' }}
                      >
                        internal/app/chat/service.go
                      </code>{' '}
                      — текстът и шрифтът вече се мащабират в реално време.
                    </p>
                  </div>
                </section>
              </div>
            )}

            {/* ── LANGUAGE SERVERS ── */}
            {activeSection === 'language_servers' && (
              <LanguageServersPanel transport={daemonTransport} locale={locale} />
            )}

            {/* ── NOTIFICATIONS ── */}
            {activeSection === 'notifications' && (
              <section className="space-y-4">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <h2 className="text-xs font-medium text-muted-foreground">Desktop Notifications</h2>
                    <p className="text-[11px] text-muted-foreground/80">
                      Native OS banners when a bot replies, asks for approval, or finishes a run.
                    </p>
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      allowDesktopNotifications()
                        .then(() =>
                          dispatchDesktopNotification({
                            title: 'Conduit',
                            subtitle: 'Test notification',
                            body: 'Desktop notifications are working.',
                            playSound: prefs.notifySound,
                          }),
                        )
                        .catch((err: unknown) => pushErrorToast(err, 'Notification was not shown'));
                    }}
                  >
                    <Bell className="h-3.5 w-3.5" />
                    <span>Send Test</span>
                  </Button>
                </div>

                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow
                    title="When to notify"
                    description="Choose whether alerts appear always or only when Conduit is in the background"
                  >
                    <Select
                      value={prefs.notifyWhen}
                      onValueChange={(v) => {
                        const next = v as DesktopNotifyWhen;
                        setPref({ notifyWhen: next });
                        if (next !== 'never') {
                          allowDesktopNotifications().catch((err: unknown) =>
                            pushErrorToast(err, 'Notifications are off'),
                          );
                        }
                      }}
                    >
                      <SelectTrigger className="w-52 h-8 text-xs" aria-label="When to notify">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="always">Always (default)</SelectItem>
                        <SelectItem value="unfocused">Only when unfocused</SelectItem>
                        <SelectItem value="never">Never (muted)</SelectItem>
                      </SelectContent>
                    </Select>
                  </SettingRow>

                  <SettingRow
                    title="Notification sound"
                    description="Play the system alert sound with desktop banners"
                  >
                    <Switch
                      checked={prefs.notifySound}
                      disabled={prefs.notifyWhen === 'never'}
                      onCheckedChange={(v) => setPref({ notifySound: v })}
                      aria-label="Notification sound"
                    />
                  </SettingRow>
                </div>

                <div
                  className={cn(
                    'rounded-xl border border-border bg-card divide-y divide-border/70 transition-opacity',
                    prefs.notifyWhen === 'never' && 'opacity-50 pointer-events-none',
                  )}
                >
                  <SettingRow
                    title="Bot replies & messages"
                    description="Notify when a bot finishes replying in a thread or direct chat"
                  >
                    <Switch
                      checked={prefs.notifyBotReplies}
                      onCheckedChange={(v) => setPref({ notifyBotReplies: v })}
                      aria-label="Notify bot replies"
                    />
                  </SettingRow>
                  <SettingRow
                    title="Needs you & Approvals"
                    description="Notify when a bot asks you a question, needs approval, hits a rate limit, or runs into a merge conflict"
                  >
                    <Switch
                      checked={prefs.notifyApprovals}
                      onCheckedChange={(v) => setPref({ notifyApprovals: v })}
                      aria-label="Notify pending approvals"
                    />
                  </SettingRow>
                  <SettingRow
                    title="Tasks & Automations completed"
                    description="Notify when a task/story moves to Review or Done, or when an automation/schedule finishes"
                  >
                    <Switch
                      checked={prefs.notifyBotDone}
                      onCheckedChange={(v) => setPref({ notifyBotDone: v })}
                      aria-label="Notify bot completion"
                    />
                  </SettingRow>
                  <SettingRow
                    title="PR & CI status updates"
                    description="Notify when a monitored PR's CI checks fail or pass and are ready for review"
                  >
                    <Switch
                      checked={prefs.notifyCIFailed}
                      onCheckedChange={(v) => setPref({ notifyCIFailed: v })}
                      aria-label="Notify CI failures"
                    />
                  </SettingRow>
                  <SettingRow
                    title={t(locale, 'plugins.notify.title')}
                    description={t(locale, 'plugins.notify.description')}
                  >
                    <Switch
                      checked={prefs.notifyPlugins}
                      onCheckedChange={(v) => setPref({ notifyPlugins: v })}
                      aria-label={t(locale, 'plugins.notify.title')}
                    />
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── KEYBOARD SHORTCUTS ── */}
            {activeSection === 'shortcuts' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Workbench Hotkeys</h2>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  {KEYBOARD_SHORTCUTS.map((sc) => (
                    <div key={sc.keys} className="flex items-center justify-between px-4 py-2.5 text-xs">
                      <span className="text-foreground/90">{sc.action}</span>
                      <kbd className="rounded border border-border bg-background/90 px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
                        {sc.keys}
                      </kbd>
                    </div>
                  ))}
                </div>
              </section>
            )}

            {/* ── PRIVACY & SECURITY ── */}
            {activeSection === 'privacy' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Local-First Security</h2>
                <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                  <SettingRow
                    title="Local-only storage"
                    description="Threads, notes, and Project Memory live strictly in local Turso (~/.conduit/conduit.db)"
                  >
                    <Badge variant="success">Verified</Badge>
                  </SettingRow>
                  <SettingRow
                    title="Secret redaction & OS Keychain"
                    description="Tokens never leave OS Keychain and are redacted from daemon logs and exports"
                  >
                    <Badge variant="success">Active</Badge>
                  </SettingRow>
                </div>
              </section>
            )}

            {/* ── STORAGE & RETENTION ── */}
            {activeSection === 'storage' && (
              <StorageRetentionPanel transport={daemonTransport} />
            )}

            {/* ── EXPERIMENTAL: VOICE ── */}
            {activeSection === 'voice' && (
              <VoiceSettingsPanel transport={daemonTransport} bots={bots} />
            )}

            {/* ── PROJECT SETTINGS ── */}
            {activeSection === 'project' && (
              <section className="space-y-2">
                <h2 className="text-xs font-medium text-muted-foreground">Project Configuration</h2>
                {activeProject ? (
                  <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
                    <SettingRow title="Repository path" description={activeProject.project.canonical_path}>
                      <Badge variant="outline" className="font-mono text-[10.5px]">
                        {activeProject.project.id}
                      </Badge>
                    </SettingRow>
                    <SettingRow
                      title="PM Source of Truth"
                      description="Built-in local Kanban by default; can link to Linear, Jira, or Spec Kit"
                    >
                      <Badge variant="secondary">Built-in Kanban</Badge>
                    </SettingRow>
                    <SettingRow
                      title="Project Scripts"
                      description="Worktree setup, test, and dev commands (.conduit/scripts)"
                    >
                      <Badge variant="outline">Auto-detect</Badge>
                    </SettingRow>
                  </div>
                ) : (
                  <div className="rounded-xl border border-border bg-card p-4 text-xs text-muted-foreground">
                    No registered projects found yet.
                  </div>
                )}
              </section>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
