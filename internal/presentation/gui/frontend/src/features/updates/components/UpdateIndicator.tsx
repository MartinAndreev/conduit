import { useState } from 'react';
import { AlertCircle, ArrowUpCircle } from 'lucide-react';
import { Spinner } from '@/shared/ui/spinner';
import { RefreshIcon } from '@/shared/ui/refresh-icon';
import { pushErrorToast } from '@/shared/ui/toast';
import { useRefresh } from '@/shared/lib/useRefresh';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type { Locale } from '@/shared/api/types';
import { useUpdates } from '../hooks/useUpdates';
import { shortVersion, updateNotice } from '../model/updates';
import { UpdateDialog } from './UpdateDialog';
import { progressText } from './UpdateProgress';

export interface UpdateIndicatorProps {
  /** Without it, like on a phone, there is only the version. */
  transport: DaemonTransport | null | undefined;
  /** The version of the daemon, for the time before the first answer and for phones. */
  version?: string;
  locale: Locale;
}

/** The version in the footer, and the newer one when there is one. */
export function UpdateIndicator({ transport, version, locale }: UpdateIndicatorProps) {
  const [open, setOpen] = useState(false);
  const { status, check } = useUpdates(transport);
  const { state: checkState, refresh } = useRefresh(
    async () => {
      const { check_problem: problem } = await check.mutateAsync();
      if (problem) throw new Error(t(locale, `updates.problem.${problem}`));
    },
    (error) => pushErrorToast(error, t(locale, 'updates.loadFailed')),
  );
  const current = status?.current_version ?? version;
  const notice = updateNotice(status);
  if (!current) return null;

  const versionText = shortVersion(current, status?.development);
  const canCheck = Boolean(status) && (notice === 'none' || notice === 'checking');
  const checking = checkState === 'running' || notice === 'checking';
  const upToDate = canCheck && !checking && checkState === 'done';
  const checkLabel = t(locale, 'updates.checkHint', { version: current });

  return (
    <span className="inline-flex items-center gap-1.5 text-[10.5px]">
      {canCheck ? (
        <button
          type="button"
          onClick={() => void refresh()}
          aria-busy={checking}
          aria-label={checkLabel}
          title={checkLabel}
          className="inline-flex cursor-pointer items-center gap-1 whitespace-nowrap rounded px-1 py-0.5 text-muted-foreground transition-colors hover:bg-accent/60 hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
        >
          <span className="font-mono">{versionText}</span>
          <RefreshIcon state={checking ? 'running' : checkState} className="h-3 w-3" />
        </button>
      ) : (
        <span
          className={cn('font-mono text-muted-foreground', status && 'hidden sm:inline')}
          title={t(locale, 'updates.current', { version: current })}
        >
          {versionText}
        </span>
      )}
      {transport && (
        <span role="status" className={cn('text-muted-foreground', !upToDate && 'sr-only')}>
          {checking ? t(locale, 'updates.checking') : upToDate ? t(locale, 'updates.upToDateShort') : ''}
        </span>
      )}
      {status && notice !== 'none' && notice !== 'checking' && (
        <button
          type="button"
          onClick={() => setOpen(true)}
          className={cn(
            'inline-flex cursor-pointer items-center gap-1 whitespace-nowrap rounded px-1.5 py-0.5 transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring',
            notice === 'failed'
              ? 'text-destructive hover:bg-destructive/10'
              : 'bg-primary/10 text-primary hover:bg-primary/20',
          )}
        >
          {notice === 'updating' && (
            <>
              <Spinner size="sm" />
              <span className="tabular-nums">{progressText(status.progress, locale)}</span>
            </>
          )}
          {notice === 'ready' && (
            <>
              <ArrowUpCircle aria-hidden className="h-3 w-3" />
              <span className="font-medium">{t(locale, 'updates.restartToUpdate')}</span>
            </>
          )}
          {notice === 'failed' && (
            <>
              <AlertCircle aria-hidden className="h-3 w-3" />
              <span>{t(locale, 'updates.failed')}</span>
            </>
          )}
          {notice === 'available' && status.offer && (
            <>
              <ArrowUpCircle aria-hidden className="h-3 w-3" />
              <span className="hidden font-mono md:inline">v{status.offer.version}</span>
              <span className="font-medium">{t(locale, 'updates.update')}</span>
            </>
          )}
        </button>
      )}
      {transport && <UpdateDialog open={open} onOpenChange={setOpen} transport={transport} locale={locale} />}
    </span>
  );
}
