import { useRef } from 'react';
import {
  Activity,
  Bell,
  BookOpen,
  Bot,
  Brain,
  Camera,
  ChevronRight,
  Clock,
  FolderGit2,
  Hourglass,
  Moon,
  RotateCcw,
  Save,
  Shield,
  Smile,
  Trash2,
  Users,
  Wrench,
} from 'lucide-react';
import { Avatar } from '@/components/ui/primitives';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { PRESET_AVATARS, useBotSettingsForm } from '@/hooks/useBotSettingsForm';
import { cn } from '@/lib/utils';
import type {
  CatalogEntryDTO,
  EffectiveBotProfile,
  SkillDTO,
  UpsertBotPayload,
} from '@/lib/types';

export interface BotSettingsPanelProps {
  bot: EffectiveBotProfile;
  projects: CatalogEntryDTO[];
  skills: SkillDTO[];
  onSave: (botId: string, payload: UpsertBotPayload) => void;
  onDeleteOrReset?: (botId: string, isBuiltin: boolean) => void;
  onOpenSoulMemory?: () => void;
  saving?: boolean;
}

export function BotSettingsPanel({
  bot,
  projects,
  skills,
  onSave,
  onDeleteOrReset,
  onOpenSoulMemory,
  saving = false,
}: BotSettingsPanelProps) {
  const fileRef = useRef<HTMLInputElement>(null);
  const { state, dispatch, modelsForHarness, handleSave, handleUploadFile } = useBotSettingsForm(bot, onSave);

  return (
    <div className="h-full overflow-y-auto bg-background">
      <div className="mx-auto max-w-2xl px-5 py-4 space-y-5">
        {/* Top Identity Card */}
        <section className="rounded-xl border border-border bg-card p-3.5 space-y-3">
          <div className="flex items-start gap-3">
            <div className="relative group">
              <button
                type="button"
                onClick={() => dispatch({ type: 'toggle_avatar_picker' })}
                className="relative block rounded-lg cursor-pointer focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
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
                className="hidden"
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  if (file) await handleUploadFile(file);
                  e.target.value = '';
                }}
              />
            </div>

            <div className="min-w-0 flex-1 space-y-1.5">
              <div className="flex items-center gap-2">
                <Input
                  value={state.name}
                  onChange={(e) => dispatch({ type: 'set_field', patch: { name: e.target.value } })}
                  aria-label="Bot name"
                  placeholder="Bot display name"
                  className="h-7 text-sm font-semibold bg-background/80"
                />
                <Badge variant={bot.is_builtin ? 'secondary' : 'default'} className="shrink-0">
                  {bot.is_builtin ? 'Built-in' : 'Custom'}
                </Badge>
              </div>
              <div className="flex items-center gap-2">
                <span className="font-mono text-[11px] text-violet-300 shrink-0">{bot.handle}</span>
                <Input
                  value={state.description}
                  onChange={(e) => dispatch({ type: 'set_field', patch: { description: e.target.value } })}
                  aria-label="Bot description"
                  placeholder="Short role description..."
                  className="h-6 text-[11.5px] text-muted-foreground bg-background/50"
                />
              </div>
            </div>

            <Button size="sm" onClick={handleSave} disabled={saving} className="shrink-0">
              <Save className="h-3.5 w-3.5" />
              <span>Save</span>
            </Button>
          </div>

          {state.showAvatarPicker && (
            <div className="rounded-lg border border-border/80 bg-background/80 p-2.5 flex flex-wrap items-center gap-2">
              <Button size="sm" variant="secondary" onClick={() => fileRef.current?.click()}>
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

        {/* AGENT SECTION */}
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
                  onValueChange={(harness) => dispatch({ type: 'set_harness', harness })}
                >
                  <SelectTrigger size="sm" aria-label="Harness" className="w-[120px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="claude">
                      <span className="h-2 w-2 rounded-full bg-amber-400" />
                      Claude
                    </SelectItem>
                    <SelectItem value="codex">
                      <span className="h-2 w-2 rounded-full bg-emerald-400" />
                      Codex
                    </SelectItem>
                    <SelectItem value="opencode">
                      <span className="h-2 w-2 rounded-full bg-sky-400" />
                      OpenCode
                    </SelectItem>
                    <SelectItem value="antigravity">
                      <span className="h-2 w-2 rounded-full bg-violet-400" />
                      Antigravity
                    </SelectItem>
                  </SelectContent>
                </Select>
                <Select
                  value={state.model}
                  onValueChange={(model) => dispatch({ type: 'set_field', patch: { model } })}
                >
                  <SelectTrigger size="sm" aria-label="Model" className="w-[168px] font-mono text-[11px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {modelsForHarness.map((m) => (
                      <SelectItem key={m} value={m} className="font-mono text-[11px]">
                        {m}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
                <Shield className="h-4 w-4 text-muted-foreground" />
                <span>Permissions</span>
              </div>
              <div className="flex items-center gap-2">
                <Badge variant="outline">{bot.role}</Badge>
                <Select
                  value={state.workspaceWritable ? 'writable' : 'readonly'}
                  onValueChange={(v) =>
                    dispatch({ type: 'set_field', patch: { workspaceWritable: v === 'writable' } })
                  }
                >
                  <SelectTrigger size="sm" aria-label="Permissions" className="w-[228px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="writable">Workspace write (Approval-gated)</SelectItem>
                    <SelectItem value="readonly">Read-only (Safe audit)</SelectItem>
                  </SelectContent>
                </Select>
              </div>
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

          <div className="rounded-xl border border-border bg-card px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 text-xs font-medium text-foreground">
              <FolderGit2 className="h-4 w-4 text-muted-foreground" />
              <span>Project</span>
            </div>
            <Select
              value={state.projectScope || '__standalone__'}
              onValueChange={(v) =>
                dispatch({ type: 'set_field', patch: { projectScope: v === '__standalone__' ? '' : v } })
              }
            >
              <SelectTrigger size="sm" aria-label="Project scope" className="w-[180px]">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__standalone__">None (standalone)</SelectItem>
                {projects.map((p) => (
                  <SelectItem key={p.project.id} value={p.project.id}>
                    {p.project.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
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
                  <span>Tools & MCP Capabilities</span>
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
                  const active = state.selectedSkills.includes(sk.id);
                  return (
                    <button
                      key={sk.id}
                      type="button"
                      onClick={() => dispatch({ type: 'toggle_skill', skillId: sk.id })}
                      className={cn(
                        'rounded-md border px-2 py-0.5 text-[11px] transition-colors cursor-pointer',
                        active
                          ? 'border-primary/50 bg-primary/15 text-violet-200'
                          : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                      )}
                    >
                      {sk.name}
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

        {/* Danger / Reset Footer */}
        {onDeleteOrReset && (
          <div className="flex items-center justify-between pt-1 pb-6">
            <button
              type="button"
              onClick={() => onDeleteOrReset(bot.id, Boolean(bot.is_builtin))}
              className="inline-flex items-center gap-1.5 text-xs font-medium text-rose-400 hover:text-rose-300 cursor-pointer"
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

            <Button size="sm" onClick={handleSave} disabled={saving}>
              <Save className="h-3.5 w-3.5" />
              <span>Save changes</span>
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}
