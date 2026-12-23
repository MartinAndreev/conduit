import { useRef } from 'react';
import { Bot, Camera, Copy, MessageSquare, Plus, Search, Settings2, Sparkles } from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { SearchableSelect } from '@/shared/ui/searchable-select';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { useBotsDirectory } from '@/features/bots';
import { pickNativeImageAvatar, resizeImageToDataURL } from '../hooks/useBotSettingsForm';
import { cn } from '@/shared/lib/utils';
import type { EffectiveBotProfile, HarnessCatalogItemDTO, UpsertBotPayload } from '@/shared/api/types';

export interface BotsDirectoryViewProps {
  bots: EffectiveBotProfile[];
  harnessesCatalog?: HarnessCatalogItemDTO[];
  onToggleBotEnabled: (botId: string, enabled: boolean) => void;
  onToggleAllBuiltins?: (enabled: boolean) => void;
  onOpenBotSettings: (botId: string) => void;
  onOpenBotChat: (botId: string) => void;
  onCreateBot: (botId: string, payload: UpsertBotPayload) => void;
  initialShowCreate?: boolean;
}

const BOT_ACCENTS: Record<string, string> = {
  assistant: 'bg-violet-500/20 text-violet-200',
  backend: 'bg-sky-500/20 text-sky-200',
  reviewer: 'bg-emerald-500/20 text-emerald-200',
  tester: 'bg-amber-500/20 text-amber-200',
};

export function BotsDirectoryView({
  bots,
  harnessesCatalog,
  onToggleBotEnabled,
  onToggleAllBuiltins,
  onOpenBotSettings,
  onOpenBotChat,
  onCreateBot,
  initialShowCreate = false,
}: BotsDirectoryViewProps) {
  const fileRef = useRef<HTMLInputElement>(null);
  const {
    state,
    dispatch,
    effectiveCatalog,
    modelsForHarness,
    builtinBots,
    customBots,
    allBuiltinsEnabled,
    enabledBuiltinsCount,
    submitCreate,
  } = useBotsDirectory(bots, initialShowCreate, onCreateBot, harnessesCatalog);

  const renderRow = (bot: EffectiveBotProfile) => (
    <div
      key={bot.id}
      className={cn(
        'flex items-center justify-between gap-3 px-3.5 py-2.5 transition-colors hover:bg-accent/35',
        !bot.enabled && 'opacity-65',
      )}
    >
      <button
        type="button"
        onClick={() => onOpenBotSettings(bot.id)}
        className="flex min-w-0 flex-1 items-center gap-3 text-left cursor-pointer"
      >
        <Avatar
          label={bot.avatar || bot.name}
          src={bot.avatar_image || undefined}
          accent={BOT_ACCENTS[bot.id]}
          size="md"
          status={bot.enabled ? 'online' : 'idle'}
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-xs font-semibold text-foreground">{bot.name}</span>
            <span className="font-mono text-[11px] text-violet-300">{bot.handle}</span>
            <Badge variant="outline" className="text-[9.5px]">
              {bot.role}
            </Badge>
            {bot.mapping?.harness && (
              <Badge variant="secondary" className="font-mono text-[9.5px]">
                {bot.mapping.harness} · {bot.mapping.model ?? 'default'}
              </Badge>
            )}
            {bot.schedule?.look_around_enabled && (
              <Badge variant="info" className="text-[9.5px]">
                Look around {bot.schedule.look_around_interval}
              </Badge>
            )}
          </div>
          <p className="truncate text-[11px] text-muted-foreground mt-0.5">{bot.description}</p>
        </div>
      </button>

      <div className="flex items-center gap-2 shrink-0">
        <Button size="sm" variant="ghost" onClick={() => onOpenBotChat(bot.id)} title="Open Home Chat">
          <MessageSquare className="h-3.5 w-3.5" />
          <span className="hidden sm:inline">Chat</span>
        </Button>
        <Button size="sm" variant="outline" onClick={() => onOpenBotSettings(bot.id)} title="Configure bot">
          <Settings2 className="h-3.5 w-3.5" />
          <span className="hidden sm:inline">Settings</span>
        </Button>
        <Switch
          checked={bot.enabled}
          onCheckedChange={(checked) => onToggleBotEnabled(bot.id, checked)}
          aria-label={`Toggle ${bot.name}`}
        />
      </div>
    </div>
  );

  return (
    <div className="flex h-full flex-col bg-background overflow-y-auto">
      {/* Header */}
      <div className="border-b border-border bg-panel/60 px-5 py-3 flex items-center justify-between gap-3">
        <div>
          <h1 className="text-sm font-semibold text-foreground flex items-center gap-2">
            <Bot className="h-4 w-4 text-violet-400" />
            <span>Bots Directory &amp; Defaults</span>
          </h1>
          <p className="text-[11px] text-muted-foreground">
            Manage all bots, toggle built-in defaults on/off, customize avatars, schedules, and notifications
          </p>
        </div>
        <Button size="sm" onClick={() => dispatch({ type: 'toggle_create' })}>
          <Plus className="h-3.5 w-3.5" />
          <span>New Bot</span>
        </Button>
      </div>

      <div className="p-5 max-w-4xl w-full mx-auto space-y-5">
        <div className="relative max-w-sm">
          <Search className="pointer-events-none absolute left-2.5 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
          <Input
            value={state.search}
            onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
            placeholder="Filter all bots by name, handle, or role..."
            className="pl-8"
          />
        </div>

        {state.showCreate && (
          <section className="rounded-xl border border-primary/40 bg-card p-4 space-y-3">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-foreground flex items-center gap-1.5">
                <Sparkles className="h-3.5 w-3.5 text-violet-400" />
                Create Custom Bot
              </span>
              <Button size="sm" variant="ghost" onClick={() => dispatch({ type: 'toggle_create', open: false })}>
                Cancel
              </Button>
            </div>

            <div className="flex items-start gap-3">
              <button
                type="button"
                onClick={async () => {
                  try {
                    const nativeResult = await pickNativeImageAvatar();
                    if (nativeResult === null) {
                      fileRef.current?.click();
                      return;
                    }
                    if (nativeResult) {
                      dispatch({ type: 'set_draft', patch: { newAvatarImage: nativeResult } });
                    }
                  } catch {
                    fileRef.current?.click();
                  }
                }}
                className="relative group rounded-lg cursor-pointer"
                title="Upload bot photo"
                aria-label="Upload bot photo"
              >
                <Avatar label={state.newName || 'NB'} src={state.newAvatarImage || undefined} size="lg" />
                <span className="absolute inset-0 flex items-center justify-center rounded-lg bg-black/55 opacity-0 group-hover:opacity-100">
                  <Camera className="h-4 w-4 text-white" />
                </span>
              </button>
              <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp,image/gif"
                className="sr-only"
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  if (!file) return;
                  try {
                    const dataUrl = await resizeImageToDataURL(file);
                    dispatch({ type: 'set_draft', patch: { newAvatarImage: dataUrl } });
                  } catch {
                    // ignore unreadable image
                  }
                  e.target.value = '';
                }}
              />

              <div className="grid flex-1 grid-cols-1 sm:grid-cols-2 gap-2.5">
                {/* Clone / Base on existing bot selector */}
                <div className="sm:col-span-2 flex items-center gap-2">
                  <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground shrink-0">
                    <Copy className="h-3 w-3 text-violet-400" />
                    Base on existing bot:
                  </span>
                  <Select
                    value={state.baseBotId}
                    onValueChange={(id) => {
                      const base = id === '__none__' ? null : bots.find((b) => b.id === id) ?? null;
                      dispatch({ type: 'apply_base_bot', bot: base });
                    }}
                  >
                    <SelectTrigger size="sm" aria-label="Base on existing bot" className="max-w-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="__none__">Blank custom bot</SelectItem>
                      {bots.map((b) => (
                        <SelectItem key={b.id} value={b.id}>
                          <span>{b.name}</span>
                          <span className="font-mono text-[10px] text-violet-300">{b.handle}</span>
                          <span className="text-[10px] text-muted-foreground">({b.role})</span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <Input
                  value={state.newName}
                  onChange={(e) => dispatch({ type: 'set_draft', patch: { newName: e.target.value } })}
                  placeholder="Bot name (e.g. Kyle)"
                />
                <Input
                  value={state.newHandle}
                  onChange={(e) => dispatch({ type: 'set_draft', patch: { newHandle: e.target.value } })}
                  placeholder="@handle (optional, auto from name)"
                />
                <Select
                  value={state.newRole}
                  onValueChange={(newRole) =>
                    dispatch({ type: 'set_draft', patch: { newRole, newWritable: newRole === 'coder' } })
                  }
                >
                  <SelectTrigger size="sm" aria-label="Bot role">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="coder">Role: coder (workspace write)</SelectItem>
                    <SelectItem value="assistant">Role: assistant (orchestrator)</SelectItem>
                    <SelectItem value="reviewer">Role: reviewer (read-only)</SelectItem>
                    <SelectItem value="architect">Role: architect (read-only)</SelectItem>
                    <SelectItem value="tester">Role: tester (QA)</SelectItem>
                  </SelectContent>
                </Select>
                <div className="flex gap-1.5">
                  <Select
                    value={state.newHarness}
                    onValueChange={(newHarness) => {
                      const entry = effectiveCatalog.find((h) => h.id === newHarness);
                      const first = entry?.models[0];
                      dispatch({
                        type: 'set_draft',
                        patch: {
                          newHarness,
                          newModel: first?.id ?? state.newModel,
                          newProviderId: first?.provider_id ?? '',
                        },
                      });
                    }}
                  >
                    <SelectTrigger size="sm" aria-label="Bot harness" className="w-[122px] shrink-0">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {effectiveCatalog.map((h) => (
                        <SelectItem key={h.id} value={h.id}>
                          {h.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <SearchableSelect
                    value={state.newModel}
                    ariaLabel="Bot model"
                    className="flex-1 min-w-0"
                    searchPlaceholder="Search models..."
                    options={modelsForHarness.map((m) => ({
                      value: m.id,
                      label: m.label,
                      sublabel: m.provider_id,
                    }))}
                    onValueChange={(newModel) => {
                      const found = modelsForHarness.find((m) => m.id === newModel);
                      dispatch({
                        type: 'set_draft',
                        patch: { newModel, newProviderId: found?.provider_id ?? state.newProviderId },
                      });
                    }}
                  />
                </div>
                <Input
                  value={state.newDesc}
                  onChange={(e) => dispatch({ type: 'set_draft', patch: { newDesc: e.target.value } })}
                  placeholder="Short description of what this bot owns..."
                  className="sm:col-span-2"
                />
              </div>
            </div>

            <div className="flex justify-end">
              <Button size="sm" onClick={submitCreate} disabled={!state.newName.trim()}>
                <Plus className="h-3.5 w-3.5" />
                <span>Create Bot</span>
              </Button>
            </div>
          </section>
        )}

        <section className="space-y-2">
          <div className="flex items-center justify-between px-1">
            <div className="flex items-center gap-2">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                Default Built-in Bots
              </span>
              <Badge variant="secondary">
                {enabledBuiltinsCount}/{builtinBots.length} active
              </Badge>
            </div>
            {onToggleAllBuiltins && (
              <label className="inline-flex items-center gap-2 text-[11px] text-muted-foreground cursor-pointer">
                <span>Enable all defaults</span>
                <Switch
                  checked={allBuiltinsEnabled}
                  onCheckedChange={(v) => onToggleAllBuiltins(v)}
                  aria-label="Enable all default bots"
                />
              </label>
            )}
          </div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70 overflow-hidden">
            {builtinBots.length === 0 ? (
              <div className="p-4 text-xs text-muted-foreground">No built-in bots match filter.</div>
            ) : (
              builtinBots.map(renderRow)
            )}
          </div>
        </section>

        <section className="space-y-2">
          <div className="flex items-center justify-between px-1">
            <div className="flex items-center gap-2">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                Custom Bots
              </span>
              <Badge variant="default">{customBots.length}</Badge>
            </div>
          </div>
          <div className="rounded-xl border border-border bg-card divide-y divide-border/70 overflow-hidden">
            {customBots.length === 0 ? (
              <div className="p-5 text-center text-xs text-muted-foreground">
                No custom bots yet. Click <span className="text-foreground font-medium">New Bot</span> to create one.
              </div>
            ) : (
              customBots.map(renderRow)
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
