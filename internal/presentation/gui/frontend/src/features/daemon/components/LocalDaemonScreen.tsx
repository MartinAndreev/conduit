import type { ReactNode } from 'react';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { LoadingState } from '@/shared/ui/spinner';
import { t } from '@/shared/lib/i18n';
import type { Locale, LocalDaemonDTO } from '@/shared/api/types';
import type { DaemonScreen } from '../model/localDaemon';

export interface LocalDaemonScreenProps {
  screen: DaemonScreen;
  status: LocalDaemonDTO | undefined;
  locale: Locale;
  onStart: () => void;
  onRestart: () => void;
  onOpenAnyway: () => void;
}

/** Stands in the window until the daemon that it needs is there. */
export function LocalDaemonScreen({ screen, status, locale, onStart, onRestart, onOpenAnyway }: LocalDaemonScreenProps) {
  const text = (key: string, values?: Record<string, string | number>) => t(locale, `daemon.${key}`, values);
  const versions = {
    app: status?.app_version ?? '',
    daemon: status?.daemon_version || text('unknownVersion'),
  };

  if (screen === 'starting') {
    return (
      <Frame>
        <LoadingState>{text('starting')}</LoadingState>
      </Frame>
    );
  }
  if (screen === 'failed') {
    return (
      <Frame
        title={text('failed.title')}
        actions={
          <Button onClick={onStart} autoFocus>
            {text('retry')}
          </Button>
        }
      >
        <p>{text(`problem.${status?.problem ?? 'not_started'}`)}</p>
        {status?.detail && (
          <Callout tone="danger">
            <span className="break-words font-mono">{status.detail}</span>
          </Callout>
        )}
        {status?.log_file && <p className="break-all text-muted-foreground">{text('log', { file: status.log_file })}</p>}
      </Frame>
    );
  }
  return (
    <Frame
      title={text(`${screen}.title`)}
      actions={
        <>
          <Button variant={screen === 'newer' ? 'default' : 'ghost'} onClick={onOpenAnyway}>
            {text('openAnyway')}
          </Button>
          {screen === 'outdated' && (
            <Button onClick={onRestart} autoFocus>
              {text('restart')}
            </Button>
          )}
        </>
      }
    >
      <p>{text(`${screen}.text`, versions)}</p>
      {screen === 'outdated' && <WhatStops work={status?.work} locale={locale} />}
    </Frame>
  );
}

function WhatStops({ work, locale }: { work: LocalDaemonDTO['work']; locale: Locale }) {
  if (!work) return <Callout tone="warning">{t(locale, 'daemon.workUnknown')}</Callout>;
  if (work.agents === 0 && work.terminals === 0) {
    return <p className="text-muted-foreground">{t(locale, 'daemon.nothingRuns')}</p>;
  }
  return (
    <Callout tone="warning" title={t(locale, 'updates.willStop')}>
      <ul>
        {work.agents > 0 && <li>{t(locale, 'updates.agents', { count: work.agents })}</li>}
        {work.terminals > 0 && <li>{t(locale, 'updates.terminals', { count: work.terminals })}</li>}
      </ul>
    </Callout>
  );
}

function Frame({ title, actions, children }: { title?: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <main
      style={{ ['--wails-draggable' as string]: 'drag' }}
      className="flex h-screen w-full items-center justify-center bg-background p-6 text-foreground"
    >
      <div className="w-full max-w-md space-y-4 text-xs leading-relaxed">
        {title && <h1 className="text-balance text-base font-semibold">{title}</h1>}
        {children}
        {actions && (
          <div style={{ ['--wails-draggable' as string]: 'no-drag' }} className="flex flex-wrap justify-end gap-2 pt-1">
            {actions}
          </div>
        )}
      </div>
    </main>
  );
}
