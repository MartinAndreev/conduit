import { useRef } from 'react';
import {
  Activity,
  AlertCircle,
  Bell,
  BookOpen,
  Bot,
  Brain,
  Camera,
  Check,
  ChevronRight,
  Clock,
  FolderGit2,
  Gauge,
  Globe,
  Hourglass,
  Loader2,
  Lock,
  Moon,
  RotateCcw,
  Save,
  Shield,
  Smile,
  Trash2,
  Users,
  Wrench,
  Zap,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EffortSlider } from '@/shared/ui/effort-slider';
import { Textarea } from '@/shared/ui/input';
import { SearchableSelect } from '@/shared/ui/searchable-select';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { PRESET_AVATARS, useBotSettingsForm } from '../hooks/useBotSettingsForm';
import { cn } from '@/shared/lib/utils';
import type {
  CatalogEntryDTO,
  EffectiveBotProfile,
  HarnessCatalogItemDTO,
  SkillDTO,
  UpsertBotPayload,
} from '@/shared/api/types';

export interface BotSettingsPanelProps {
  bot: EffectiveBotProfile;
  projects: CatalogEntryDTO[];
  skills: SkillDTO[];
  harnessesCatalog?: HarnessCatalogItemDTO[];
  onSave: (botId: string, payload: UpsertBotPayload) => void | Promise<void>;
  onDeleteOrReset?: (botId: string, isBuiltin: boolean) => void;
  onOpenSoulMemory?: () => void;
  saving?: boolean;
}

const BOT_CONTEXT_WINDOW_PRESETS: Array<{ tokens: number; label: string }> = [
  { tokens: 0, label: 'Auto' },
  { tokens: 200_000, label: '200k' },
  { tokens: 400_000, label: '400k' },
  { tokens: 1_000_000, label: '1M' },
];

const HARNESS_DOT: Record<string, string> = {
  claude: 'bg-amber-400',
  codex: 'bg-emerald-400',
  opencode: 'bg-sky-400',
  antigravity: 'bg-violet-400',
};

export function BotSettingsPanel({
  bot,
  projects,
  skills,
  harnessesCatalog,
  onSave,
  onDeleteOrReset,
  onOpenSoulMemory,
  saving = false,
}: BotSettingsPanelProps) {
  const fileRef = useRef<HTMLInputElement>(null);
  const {
    state,
    dispatch,
    effectiveCatalog,
    activeHarness,
    modelsForHarness,
    isDirty,
    handleSave,
    handleUploadFile,
    handlePickPhoto,
  } = useBotSettingsForm(bot, onSave, harnessesCatalog);
  // An empty list means the model has no choice of effort.
  const effortLevels =
    modelsForHarness.find((m) => m.id === state.model)?.effort_levels ?? activeHarness?.effort_levels;
  const isSaving = saving || state.saveStatus === 'saving';

  const permissionModes = activeHarness?.permission_modes ?? [
    { id: 'writable', label: 'Workspace write (approval-gated)', writable: true },
    { id: 'readonly', label: 'Read-only (safe audit)', writable: false },
  ];
  const currentPermissionValue =
    permissionModes.find((m) => m.writable === state.workspaceWritable)?.id ?? permissionModes[0]?.id ?? 'writable';

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      <div className="flex-1 min-h-0 overflow-y-auto">
        <div className="mx-auto max-w-2xl px-5 py-4 pb-6 space-y-5">
        {/* Polished Orca-style Identity Card */}
        <section className="rounded-xl border border-border bg-card p-4 space-y-3.5">
          <div className="flex items-start gap-3.5">
            <div className="relative group shrink-0 mt-0.5">
              <button
                type="button"
                onClick={() => dispatch({ type: 'toggle_avatar_picker' })}
                className="relative block rounded-xl cursor-pointer focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
                title="Change bot photo or icon"
                aria-label="Change bot photo"
              >
                <Avatar
                  label={state.avatar || state.name}
                  src={state.avatarImage || undefined}
                  size="lg"
                  status={state.enabled ? 'online' : 'idle'}
                />
                <span className="absolute inset-0 flex items-center justify-center rounded-lg bg-black/55 opacity-0 group-hover:opacity-100 transition-opacity">
                  <Camera className="h-4 w-4 text-white" />
                </span>
              </button>
              <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp,image/svg+xml"
                className="sr-only"
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  if (file) await handleUploadFile(file);
                  e.target.value = '';
                }}
              />
            </div>

            <div className="min-w-0 flex-1 space-y-1.5">
              <div className="flex items-center gap-2">
                <input
                  value={state.name}
                  onChange={(e) =>
                    dispatch({ type: 'set_name', name: e.target.value, isBuiltin: Boolean(bot.is_builtin) })
                  }
                  aria-label="Bot name"
                  placeholder="Bot display name"
                  className="h-8 w-full min-w-0 flex-1 rounded-md border border-border/70 bg-background/50 px-2.5 text-sm font-semibold text-foreground hover:border-border focus:border-input focus:bg-background focus:outline-none focus:ring-1 focus:ring-ring transition-colors"
                />
                <Badge variant={bot.is_builtin ? 'secondary' : 'default'} className="shrink-0">
                  {bot.is_builtin ? 'Built-in' : 'Custom'}
                </Badge>
              </div>

              {/* Handle: immutable pill for built-in bots; auto-synced & editable for custom bots */}
              <div className="flex items-center gap-1.5">
                {bot.is_builtin ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <span className="inline-flex items-center gap-1 rounded bg-background/70 border border-border/70 px-1.5 py-0.5 font-mono text-[11px] text-violet-300">
                        {bot.handle}
                        <Lock className="h-2.5 w-2.5 text-muted-foreground/70" />
                      </span>
                    </TooltipTrigger>
                    <TooltipContent side="bottom">
                      Built-in handle stays fixed so system workflows and @mentions never break
                    </TooltipContent>
                  </Tooltip>
                ) : (
                  <div className="inline-flex items-center rounded-md border border-input/80 bg-background/70 px-1.5 h-6 focus-within:ring-1 focus-within:ring-ring">
                    <span className="font-mono text-[11px] text-violet-300">@</span>
                    <input
                      value={state.handleSlug}
                      onChange={(e) => dispatch({ type: 'set_handle_slug', value: e.target.value })}
                      aria-label="Bot handle"
                      placeholder="bot-handle"
                      className="w-36 bg-transparent font-mono text-[11px] text-violet-200 focus:outline-none"
                    />
                  </div>
                )}
                <span className="text-[10.5px] text-muted-foreground/80">· {bot.role}</span>
              </div>
            </div>
          </div>

          {/* Full-width description field so long text never clips */}
          <div className="space-y-1">
            <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
              Description
            </label>
            <Textarea
              rows={2}
              value={state.description}
              onChange={(e) => dispatch({ type: 'set_field', patch: { description: e.target.value } })}
              aria-label="Bot description"
              placeholder="Describe what this bot owns and when to mention it..."
              className="text-xs leading-relaxed text-foreground/90 bg-background/60 resize-none"
            />
          </div>

          {state.showAvatarPicker && (
            <div className="rounded-lg border border-border/80 bg-background/80 p-2.5 flex flex-wrap items-center gap-2">
              <Button size="sm" variant="secondary" onClick={() => void handlePickPhoto(() => fileRef.current?.click())}>
                <Camera className="h-3 w-3" /> Upload photo
              </Button>
              {state.avatarImage && (
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => dispatch({ type: 'set_field', patch: { avatarImage: '' } })}
                >
                  Remove photo
                </Button>
              )}
              <div className="h-4 w-[1px] bg-border mx-1" />
              <div className="flex items-center gap-1">
                {PRESET_AVATARS.map((emoji) => (
                  <button
                    key={emoji}
                    type="button"
                    onClick={() => dispatch({ type: 'select_preset_avatar', emoji })}
                    className={cn(
                      'h-7 w-7 rounded-md border text-sm hover:bg-accent cursor-pointer',
                      state.avatar === emoji && !state.avatarImage
                        ? 'border-primary bg-primary/15'
                        : 'border-border/70',
                    )}
                  >
                    {emoji}
                  </button>
                ))}
              </div>
            </div>
          )}
        </section>

        {/* AGENT SECTION — live harness & model catalog */}
        <section className="space-y-1.5">
          <div className="px-1 text-[11px] font-medium text-muted-foreground">Agent</div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Bot className="h-4 w-4 text-muted-foreground" />
                <span>Agent and model</span>
              </div>
              <div className="flex items-center gap-1.5">
                <Select
                  value={state.harness}
                  onValueChange={(harness) =>
                    dispatch({ type: 'set_harness', harness, catalog: effectiveCatalog })
                  }
                >
                  <SelectTrigger size="sm" aria-label="Harness" className="w-[132px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {effectiveCatalog.map((h) => (
                      <SelectItem key={h.id} value={h.id}>
                        <span
                          className={cn(
                            'h-2 w-2 rounded-full',
                            h.installed ? (HARNESS_DOT[h.id] ?? 'bg-primary') : 'bg-muted-foreground/40',
                          )}
                        />
                        <span>{h.label}</span>
                        {!h.installed && (
                          <span className="ml-1 text-[9.5px] text-muted-foreground">(not installed)</span>
                        )}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <SearchableSelect
                  value={state.model}
                  ariaLabel="Model"
                  className="w-[228px]"
                  searchPlaceholder={`Search ${activeHarness?.label ?? 'models'}...`}
                  options={modelsForHarness.map((m) => ({
                    value: m.id,
                    label: m.label,
                    sublabel: m.provider_id,
                  }))}
                  onValueChange={(modelId) => {
                    const found = modelsForHarness.find((m) => m.id === modelId);
                    dispatch({ type: 'set_model', model: modelId, providerId: found?.provider_id ?? '' });
                  }}
                />
              </div>
            </div>

            {/* Reasoning Effort Slider */}
            {effortLevels?.length !== 0 && (
              <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
                <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                  <Gauge className="h-4 w-4 text-muted-foreground" />
                  <span>Reasoning effort</span>
                </div>
                <EffortSlider
                  value={state.effort}
                  levels={effortLevels}
                  onChange={(effort) => dispatch({ type: 'set_field', patch: { effort } })}
                />
              </div>
            )}

            {/* Context Window Limit */}
            {(() => {
              const selectedModel = modelsForHarness.find((m) => m.id === state.model);
              const maxWin = selectedModel?.context_window_tokens ?? 1_000_000;
              const presets = BOT_CONTEXT_WINDOW_PRESETS.filter(
                (p) => p.tokens === 0 || p.tokens <= maxWin,
              );
              const speedModes = selectedModel?.speed_modes ?? [];
              return (
                <>
                  {presets.length > 1 && (
                    <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                          <Brain className="h-4 w-4 text-muted-foreground" />
                          <span>Context window</span>
                        </div>
                        <p className="pl-6.5 text-[10.5px] text-muted-foreground">
                          Cap active context to save tokens (passes --autocompact to Claude)
                        </p>
                      </div>
                      <div
                        role="radiogroup"
                        aria-label="Default context window"
                        className="inline-flex shrink-0 items-center rounded-md border border-border/80 bg-background/70 p-0.5 text-[11px]"
                      >
                        {presets.map((preset) => {
                          const checked = state.contextWindowTokens === preset.tokens;
                          return (
                            <button
                              key={preset.label}
                              type="button"
                              role="radio"
                              aria-checked={checked}
                              onClick={() =>
                                dispatch({
                                  type: 'set_field',
                                  patch: { contextWindowTokens: preset.tokens },
                                })
                              }
                              className={cn(
                                'rounded px-2.5 py-1 font-medium transition-colors cursor-pointer',
                                checked
                                  ? preset.tokens > 0
                                    ? 'bg-sky-500/20 text-sky-200'
                                    : 'bg-accent text-foreground'
                                  : 'text-muted-foreground hover:text-foreground',
                              )}
                            >
                              {preset.label}
                            </button>
                          );
                        })}
                      </div>
                    </div>
                  )}

                  {speedModes.length > 0 && (
                    <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
                      <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                        <Zap className="h-4 w-4 text-amber-400" />
                        <span>Speed mode</span>
                      </div>
                      <div
                        role="radiogroup"
                        aria-label="Default speed mode"
                        className="inline-flex shrink-0 items-center rounded-md border border-border/80 bg-background/70 p-0.5 text-[11px]"
                      >
                        <button
                          type="button"
                          role="radio"
                          aria-checked={!state.speedMode}
                          onClick={() =>
                            dispatch({ type: 'set_field', patch: { speedMode: '' } })
                          }
                          className={cn(
                            'rounded px-2.5 py-1 font-medium transition-colors cursor-pointer',
                            !state.speedMode
                              ? 'bg-accent text-foreground'
                              : 'text-muted-foreground hover:text-foreground',
                          )}
                        >
                          Standard
                        </button>
                        {speedModes.map((mode) => {
                          const checked = state.speedMode.toLowerCase() === mode.id.toLowerCase();
                          return (
                            <button
                              key={mode.id}
                              type="button"
                              role="radio"
                              aria-checked={checked}
                              onClick={() =>
                                dispatch({ type: 'set_field', patch: { speedMode: mode.id } })
                              }
                              className={cn(
                                'inline-flex items-center gap-1 rounded px-2.5 py-1 font-medium transition-colors cursor-pointer',
                                checked
                                  ? 'bg-amber-500/20 text-amber-200'
                                  : 'text-muted-foreground hover:text-foreground',
                              )}
                            >
                              <Zap className="h-3 w-3 fill-current" />
                              <span>{mode.label}</span>
                            </button>
                          );
                        })}
                      </div>
                    </div>
                  )}
                </>
              );
            })()}

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Shield className="h-4 w-4 text-muted-foreground" />
                <span>Permissions</span>
              </div>
              <div className="flex items-center gap-2">
                <Badge variant="outline">{bot.role}</Badge>
                <Select
                  value={currentPermissionValue}
                  onValueChange={(modeId) => {
                    const mode = permissionModes.find((m) => m.id === modeId);
                    if (mode) {
                      dispatch({ type: 'set_field', patch: { workspaceWritable: mode.writable } });
                    }
                  }}
                >
                  <SelectTrigger size="sm" aria-label="Permissions" className="w-[238px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {permissionModes.map((m) => (
                      <SelectItem key={m.id} value={m.id}>
                        {m.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 min-w-0">
                <Globe className="h-4 w-4 shrink-0 text-muted-foreground" />
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Browser access</div>
                  <div className="text-[10.5px] text-muted-foreground">
                    Open and inspect pages in Conduit&apos;s embedded browser
                  </div>
                </div>
              </div>
              <Switch
                checked={state.browserAccess}
                onCheckedChange={(browserAccess) =>
                  dispatch({ type: 'set_field', patch: { browserAccess } })
                }
                aria-label="Browser access"
              />
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Activity className="h-4 w-4 text-muted-foreground" />
                <span>Active</span>
              </div>
              <Switch
                checked={state.enabled}
                onCheckedChange={(enabled) => dispatch({ type: 'set_field', patch: { enabled } })}
                aria-label="Bot active"
              />
            </div>
          </div>

          <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
            <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <FolderGit2 className="h-4 w-4 text-muted-foreground" />
                <span>Project Scope</span>
              </div>
              <Select
                value={state.projectScope || '__all__'}
                onValueChange={(v) =>
                  dispatch({ type: 'set_field', patch: { projectScope: v === '__all__' ? '' : v } })
                }
              >
                <SelectTrigger size="sm" aria-label="Project scope" className="w-[196px]">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__all__">All projects (default)</SelectItem>
                  {projects.map((p) => (
                    <SelectItem key={p.project.id} value={p.project.id}>
                      Only: {p.project.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {(!state.projectScope || state.projectScope === 'all') && projects.length > 0 && (
              <div className="px-3.5 py-2.5 space-y-2">
                <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                  <span>Active in projects</span>
                  <span>
                    {projects.filter((p) => !state.excludedProjects.includes(p.project.id)).length}/{projects.length} enabled
                  </span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {projects.map((p) => {
                    const excluded = state.excludedProjects.includes(p.project.id);
                    return (
                      <button
                        key={p.project.id}
                        type="button"
                        onClick={() =>
                          dispatch({ type: 'toggle_excluded_project', projectId: p.project.id })
                        }
                        className={cn(
                          'inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] transition-colors cursor-pointer',
                          excluded
                            ? 'border-border/60 bg-background/40 text-muted-foreground/70 line-through hover:text-foreground'
                            : 'border-primary/45 bg-primary/15 text-foreground hover:bg-primary/25',
                        )}
                        title={
                          excluded
                            ? `Click to re-enable bot in ${p.project.name}`
                            : `Click to remove bot from ${p.project.name}`
                        }
                      >
                        {!excluded && <Check className="h-2.5 w-2.5 text-emerald-400" />}
                        <span>{p.project.name}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        </section>

        {/* SCHEDULE SECTION */}
        <section className="space-y-1.5">
          <div className="px-1 text-[11px] font-medium text-muted-foreground">Schedule</div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Clock className="h-4 w-4 text-muted-foreground" />
                <span>Look around</span>
              </div>
              <div className="flex items-center gap-2.5">
                <Select
                  value={state.schedule.look_around_interval}
                  disabled={!state.schedule.look_around_enabled}
                  onValueChange={(look_around_interval) =>
                    dispatch({ type: 'patch_schedule', patch: { look_around_interval } })
                  }
                >
                  <SelectTrigger size="xs" aria-label="Look around interval" className="w-[74px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="1h">1h</SelectItem>
                    <SelectItem value="4h">4h</SelectItem>
                    <SelectItem value="12h">12h</SelectItem>
                    <SelectItem value="24h">24h</SelectItem>
                  </SelectContent>
                </Select>
                <Switch
                  checked={state.schedule.look_around_enabled}
                  onCheckedChange={(v) =>
                    dispatch({ type: 'patch_schedule', patch: { look_around_enabled: v } })
                  }
                  aria-label="Enable look around"
                />
              </div>
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Moon className="h-4 w-4 text-muted-foreground" />
                <span>Memory upkeep</span>
              </div>
              <div className="flex items-center gap-2.5">
                <Select
                  value={state.schedule.memory_upkeep_cadence}
                  disabled={!state.schedule.memory_upkeep_enabled}
                  onValueChange={(memory_upkeep_cadence) =>
                    dispatch({ type: 'patch_schedule', patch: { memory_upkeep_cadence } })
                  }
                >
                  <SelectTrigger size="xs" aria-label="Memory upkeep cadence" className="w-[106px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="daily">Every day</SelectItem>
                    <SelectItem value="weekly">Every week</SelectItem>
                  </SelectContent>
                </Select>
                <Switch
                  checked={state.schedule.memory_upkeep_enabled}
                  onCheckedChange={(v) =>
                    dispatch({ type: 'patch_schedule', patch: { memory_upkeep_enabled: v } })
                  }
                  aria-label="Enable memory upkeep"
                />
              </div>
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Hourglass className="h-4 w-4 text-muted-foreground" />
                <span>Mark items stale after</span>
              </div>
              <Select
                value={String(state.schedule.stale_after_days)}
                onValueChange={(v) =>
                  dispatch({ type: 'patch_schedule', patch: { stale_after_days: Number(v) } })
                }
              >
                <SelectTrigger size="sm" aria-label="Mark items stale after" className="w-[104px]">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="3">3 days</SelectItem>
                  <SelectItem value="5">5 days</SelectItem>
                  <SelectItem value="7">7 days</SelectItem>
                  <SelectItem value="14">14 days</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </section>

        {/* SOUL AND MEMORY SHORTCUTS */}
        <section className="space-y-1.5">
          <div className="px-1 text-[11px] font-medium text-muted-foreground">Soul and memory</div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
            <button
              type="button"
              onClick={onOpenSoulMemory}
              className="w-full flex items-center justify-between px-3.5 py-2.5 text-xs font-medium text-foreground hover:bg-accent/50 transition-colors cursor-pointer rounded-t-xl"
            >
              <span className="flex items-center gap-2.5">
                <Smile className="h-4 w-4 text-muted-foreground" />
                <span>Soul (`SOUL.md`)</span>
              </span>
              <ChevronRight className="h-4 w-4 text-muted-foreground" />
            </button>
            <button
              type="button"
              onClick={onOpenSoulMemory}
              className="w-full flex items-center justify-between px-3.5 py-2.5 text-xs font-medium text-foreground hover:bg-accent/50 transition-colors cursor-pointer rounded-b-xl"
            >
              <span className="flex items-center gap-2.5">
                <Brain className="h-4 w-4 text-muted-foreground" />
                <span>Memory (Global + Project)</span>
              </span>
              <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                <span>2 layers</span>
                <ChevronRight className="h-4 w-4" />
              </span>
            </button>
          </div>
        </section>

        {/* ACCESS SECTION */}
        <section className="space-y-1.5">
          <div className="px-1 text-[11px] font-medium text-muted-foreground">Access</div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Users className="h-4 w-4 text-muted-foreground" />
                <span>Who can ask</span>
              </div>
              <Select
                value={state.accessPolicy}
                onValueChange={(v) =>
                  dispatch({
                    type: 'set_field',
                    patch: { accessPolicy: v as 'only_you' | 'all_threads' | 'mentioned_only' },
                  })
                }
              >
                <SelectTrigger size="sm" aria-label="Who can ask" className="w-[192px]">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="only_you">Only you</SelectItem>
                  <SelectItem value="mentioned_only">Only when @mentioned</SelectItem>
                  <SelectItem value="all_threads">All thread bots &amp; humans</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="px-3.5 py-2.5 space-y-2">
              <button
                type="button"
                onClick={() => dispatch({ type: 'toggle_tools_detail' })}
                className="w-full flex items-center justify-between text-xs font-medium text-foreground cursor-pointer"
              >
                <span className="flex items-center gap-2.5">
                  <Wrench className="h-4 w-4 text-muted-foreground" />
                  <span>Tools &amp; MCP Capabilities</span>
                </span>
                <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
                  <span>{bot.effective_capabilities.length}</span>
                  <ChevronRight
                    className={cn('h-4 w-4 transition-transform', state.showToolsDetail && 'rotate-90')}
                  />
                </span>
              </button>
              {state.showToolsDetail && (
                <div className="flex flex-wrap gap-1.5 pt-1">
                  {bot.effective_capabilities.map((cap) => (
                    <Badge key={cap} variant="outline" className="font-mono text-[10px]">
                      {cap}
                    </Badge>
                  ))}
                </div>
              )}
            </div>

            <div className="px-3.5 py-2.5 space-y-2">
              <div className="flex items-center justify-between text-xs font-medium text-foreground">
                <span className="flex items-center gap-2.5">
                  <BookOpen className="h-4 w-4 text-muted-foreground" />
                  <span>Skills</span>
                </span>
                <span className="text-[11px] text-muted-foreground">{state.selectedSkills.length} enabled</span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {skills.map((sk) => {
                  const isPrivate = sk.owner_bot_id === bot.id;
                  const active = isPrivate || state.selectedSkills.includes(sk.id);
                  return (
                    <button
                      key={sk.id}
                      type="button"
                      title={sk.description || sk.name}
                      disabled={isPrivate}
                      onClick={() => !isPrivate && dispatch({ type: 'toggle_skill', skillId: sk.id })}
                      className={cn(
                        'inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] transition-colors',
                        isPrivate ? 'cursor-default' : 'cursor-pointer',
                        active
                          ? 'border-primary/50 bg-primary/15 text-violet-200'
                          : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <span>{sk.name}</span>
                      {isPrivate && (
                        <span className="rounded bg-primary/25 px-1 text-[9px] text-violet-100">
                          private
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        </section>

        {/* NOTIFICATIONS SECTION */}
        <section className="space-y-1.5">
          <div className="px-1 text-[11px] font-medium text-muted-foreground flex items-center gap-1.5">
            <Bell className="h-3 w-3" />
            <span>Notifications</span>
          </div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
            <div className="flex items-center justify-between gap-4 px-3.5 py-2.5">
              <div>
                <div className="text-xs font-medium text-foreground">Mute notifications</div>
                <div className="text-[11px] text-muted-foreground">
                  Stop sending system notifications. Unread indicators still appear.
                </div>
              </div>
              <Switch
                checked={state.notifications.mute_all}
                onCheckedChange={(v) => dispatch({ type: 'patch_notifications', patch: { mute_all: v } })}
                aria-label="Mute notifications"
              />
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <span className="text-xs text-foreground/95">Needs permission</span>
              <Switch
                disabled={state.notifications.mute_all}
                checked={state.notifications.needs_permission}
                onCheckedChange={(v) =>
                  dispatch({ type: 'patch_notifications', patch: { needs_permission: v } })
                }
                aria-label="Needs permission notification"
              />
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <span className="text-xs text-foreground/95">Task complete</span>
              <Switch
                disabled={state.notifications.mute_all}
                checked={state.notifications.task_complete}
                onCheckedChange={(v) => dispatch({ type: 'patch_notifications', patch: { task_complete: v } })}
                aria-label="Task complete notification"
              />
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <span className="text-xs text-foreground/95">Couldn&apos;t finish</span>
              <Switch
                disabled={state.notifications.mute_all}
                checked={state.notifications.couldnt_finish}
                onCheckedChange={(v) => dispatch({ type: 'patch_notifications', patch: { couldnt_finish: v } })}
                aria-label="Couldnt finish notification"
              />
            </div>
          </div>
        </section>
        </div>
      </div>

      {/* Single sticky footer with Reset/Delete, live save status, and Save changes */}
      <div className="shrink-0 border-t border-border/80 bg-panel/90 backdrop-blur-sm">
        <div className="mx-auto flex max-w-2xl items-center justify-between gap-3 px-5 py-2.5">
          <div>
            {onDeleteOrReset && (
              <button
                type="button"
                onClick={() => onDeleteOrReset(bot.id, Boolean(bot.is_builtin))}
                disabled={isSaving}
                className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-400 hover:text-rose-300 disabled:opacity-50 cursor-pointer"
              >
                {bot.is_builtin ? (
                  <>
                    <RotateCcw className="h-3.5 w-3.5" />
                    <span>Reset built-in bot to defaults</span>
                  </>
                ) : (
                  <>
                    <Trash2 className="h-3.5 w-3.5" />
                    <span>Delete bot...</span>
                  </>
                )}
              </button>
            )}
          </div>

          <div className="flex items-center gap-3 min-w-0">
            {state.saveStatus === 'saving' || saving ? (
              <span className="inline-flex items-center gap-1.5 text-[11px] text-violet-300">
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                <span>Saving changes…</span>
              </span>
            ) : state.saveStatus === 'saved' ? (
              <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-emerald-400">
                <Check className="h-3.5 w-3.5" />
                <span>Saved</span>
              </span>
            ) : state.saveStatus === 'error' ? (
              <span
                title={state.saveError ?? 'Save failed'}
                className="inline-flex items-center gap-1.5 text-[11px] text-rose-400 max-w-[220px] truncate"
              >
                <AlertCircle className="h-3.5 w-3.5 shrink-0" />
                <span className="truncate">{state.saveError ?? 'Save failed'}</span>
              </span>
            ) : isDirty ? (
              <span className="inline-flex items-center gap-1.5 text-[11px] text-amber-300/90">
                <span className="h-1.5 w-1.5 rounded-full bg-amber-400" />
                <span>Unsaved changes</span>
              </span>
            ) : null}

            <Button size="sm" onClick={() => void handleSave()} disabled={isSaving || !state.model} className="shrink-0">
              {isSaving ? (
                <>
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  <span>Saving…</span>
                </>
              ) : state.saveStatus === 'saved' ? (
                <>
                  <Check className="h-3.5 w-3.5" />
                  <span>Saved</span>
                </>
              ) : (
                <>
                  <Save className="h-3.5 w-3.5" />
                  <span>Save changes</span>
                </>
              )}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
