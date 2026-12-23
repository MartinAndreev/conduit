import { CheckCircle2, Cpu, Languages, RefreshCw, Server } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { EffectiveBotProfile, HealthStatus, Locale, StartupState, WSConnectionState } from '@/lib/types';

export interface SettingsViewProps {
  locale: Locale;
  onChangeLocale: (locale: Locale) => void;
  health: HealthStatus | null;
  startup: StartupState | null;
  bots: EffectiveBotProfile[];
  wsState: WSConnectionState;
  wsCursor: number;
  onReconnectWS?: () => void;
}

export function SettingsView({
  locale,
  onChangeLocale,
  health,
  startup,
  bots,
  wsState,
  wsCursor,
  onReconnectWS,
}: SettingsViewProps) {
  const observations = startup?.snapshot.observations ?? [];

  return (
    <div className="flex h-full flex-col bg-background overflow-y-auto">
      <div className="border-b border-border bg-panel/50 px-5 py-3 flex items-center justify-between">
        <div>
          <h1 className="text-sm font-semibold text-foreground">Settings & Daemon Diagnostics</h1>
          <p className="text-[11px] text-muted-foreground">
            Thin React SPA connected to the local Go headless daemon
          </p>
        </div>
        {onReconnectWS && (
          <Button size="sm" variant="outline" onClick={onReconnectWS}>
            <RefreshCw className="h-3 w-3" />
            <span>Reconnect WS</span>
          </Button>
        )}
      </div>

      <div className="p-5 max-w-4xl space-y-5">
        {/* Language & Daemon Connection */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <section className="rounded-lg border border-border bg-card p-3.5 space-y-2.5">
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <Languages className="h-3.5 w-3.5 text-violet-400" />
              <span>Presentation Language</span>
            </div>
            <div className="flex gap-2">
              {(['en', 'bg'] as const).map((lang) => (
                <button
                  key={lang}
                  type="button"
                  onClick={() => onChangeLocale(lang)}
                  className={cn(
                    'flex-1 rounded-md border px-3 py-1.5 text-xs font-medium cursor-pointer transition-colors',
                    locale === lang
                      ? 'border-primary bg-primary/15 text-foreground'
                      : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                  )}
                >
                  {lang === 'en' ? 'English (EN)' : 'Български (BG)'}
                </button>
              ))}
            </div>
          </section>

          <section className="rounded-lg border border-border bg-card p-3.5 space-y-2">
            <div className="flex items-center justify-between">
              <span className="flex items-center gap-1.5 text-xs font-semibold">
                <Server className="h-3.5 w-3.5 text-emerald-400" />
                <span>Daemon Runtime</span>
              </span>
              <Badge variant={wsState === 'connected' ? 'success' : 'warning'}>{wsState}</Badge>
            </div>
            <div className="grid grid-cols-2 gap-y-1 text-[11px] font-mono text-muted-foreground">
              <span>Instance</span>
              <span className="text-foreground/90 truncate">{health?.instance_id || 'local'}</span>
              <span>PID / State</span>
              <span className="text-foreground/90">
                {health?.pid ?? '—'} · {health?.state ?? 'running'}
              </span>
              <span>Event Cursor</span>
              <span className="text-foreground/90">#{wsCursor}</span>
            </div>
          </section>
        </div>

        {/* Detected Harnesses */}
        <section className="rounded-lg border border-border bg-card p-3.5 space-y-2.5">
          <div className="flex items-center gap-1.5 text-xs font-semibold">
            <Cpu className="h-3.5 w-3.5 text-sky-400" />
            <span>Detected Local Harnesses ({observations.length})</span>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
            {observations.map((obs) => (
              <div key={obs.harness} className="rounded-md border border-border/70 bg-background/70 p-2.5 space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold capitalize">{obs.harness}</span>
                  <Badge variant={obs.kind === 'available' ? 'success' : 'secondary'}>
                    <CheckCircle2 className="h-2.5 w-2.5" /> {obs.kind}
                  </Badge>
                </div>
                <div className="font-mono text-[10px] text-muted-foreground truncate">{obs.version || obs.path || '—'}</div>
                <div className="text-[10px] text-muted-foreground">
                  Protocol: <span className="text-foreground/85">{obs.capabilities.session_protocol}</span>
                </div>
              </div>
            ))}
          </div>
        </section>

        {/* Bot Harness Mappings */}
        <section className="rounded-lg border border-border bg-card p-3.5 space-y-2">
          <div className="text-xs font-semibold">Bot → Harness Mappings</div>
          <div className="divide-y divide-border/60">
            {bots.map((bot) => (
              <div key={bot.id} className="flex items-center justify-between py-1.5 text-xs">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-violet-300">{bot.handle}</span>
                  <span className="text-foreground/90">{bot.name}</span>
                </div>
                <div className="flex items-center gap-2 font-mono text-[11px]">
                  <Badge variant="outline">{bot.mapping?.harness || 'unmapped'}</Badge>
                  <span className="text-muted-foreground">{bot.mapping?.model || 'default'}</span>
                </div>
              </div>
            ))}
          </div>
        </section>
      </div>
    </div>
  );
}
