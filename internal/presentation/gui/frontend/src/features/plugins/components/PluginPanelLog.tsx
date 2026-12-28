import { useEffect, useRef, useSyncExternalStore } from 'react';
import { ScrollText, Trash2, X } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import { HintTooltip } from '@/shared/ui/tooltip';
import type { PanelLog } from '../lib/panelLog';
import type { LogLevel } from '../model/panelMessages';

const TONES: Record<LogLevel, string> = {
  debug: 'text-muted-foreground',
  info: 'text-foreground/90',
  warn: 'text-warning',
  error: 'text-destructive',
};

export function PluginPanelLogButton({ log, locale, onOpen }: { log: PanelLog; locale: Locale; onOpen: () => void }) {
  const entries = useSyncExternalStore(log.subscribe, log.snapshot);
  const hasErrors = entries.some((entry) => entry.level === 'error');
  const hasWarnings = entries.some((entry) => entry.level === 'warn');
  return (
    <HintTooltip label={t(locale, 'plugins.log.open')} side="left">
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label={t(locale, 'plugins.log.open')}
        onClick={onOpen}
        className="absolute bottom-1.5 right-2 z-10 bg-background/70 opacity-45 hover:opacity-100 focus-visible:opacity-100"
      >
        <ScrollText className="h-3.5 w-3.5" />
        {(hasErrors || hasWarnings) && (
          <span
            aria-hidden
            className={cn('absolute right-0.5 top-0.5 h-1.5 w-1.5 rounded-full', hasErrors ? 'bg-destructive' : 'bg-warning')}
          />
        )}
      </Button>
    </HintTooltip>
  );
}

/** Warnings, errors and console lines of one panel, for the person who writes the plugin. */
export function PluginPanelLogView({
  log,
  locale,
  onClose,
  onRestart,
}: {
  log: PanelLog;
  locale: Locale;
  onClose: () => void;
  onRestart: () => void;
}) {
  const entries = useSyncExternalStore(log.subscribe, log.snapshot);
  const list = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (list.current) list.current.scrollTop = list.current.scrollHeight;
  }, [entries]);

  return (
    <section aria-label={t(locale, 'plugins.log.title')} className="flex h-44 shrink-0 flex-col border-t border-border bg-panel">
      <div className="flex items-center gap-1 border-b border-border/60 px-2 py-1">
        <span className="flex-1 truncate text-[11px] font-semibold">{t(locale, 'plugins.log.title')}</span>
        <Button size="sm" variant="ghost" onClick={onRestart}>
          {t(locale, 'plugins.panel.restart')}
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label={t(locale, 'plugins.log.clear')} onClick={() => log.clear()}>
          <Trash2 className="h-3 w-3" />
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label={t(locale, 'plugins.log.close')} onClick={onClose}>
          <X className="h-3.5 w-3.5" />
        </Button>
      </div>
      <div ref={list} className="min-h-0 flex-1 select-text overflow-auto px-2 py-1 font-mono text-[10.5px] leading-relaxed">
        {entries.length === 0 && (
          <p className="font-sans text-muted-foreground">{t(locale, 'plugins.log.empty')}</p>
        )}
        {entries.map((entry) => (
          <div key={entry.id} className={cn('flex gap-2 whitespace-pre-wrap [overflow-wrap:anywhere]', TONES[entry.level])}>
            <span className="shrink-0 text-muted-foreground/70">{new Date(entry.at).toLocaleTimeString()}</span>
            <span className="w-[5ch] shrink-0 whitespace-nowrap">{entry.level}</span>
            <span className="min-w-0">{entry.text}</span>
          </div>
        ))}
      </div>
    </section>
  );
}
