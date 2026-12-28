import { useState } from 'react';
import { AlertCircle, ArrowUpCircle } from 'lucide-react';
import { Spinner } from '@/shared/ui/spinner';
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
  const { status } = useUpdates(transport);
  const current = status?.current_version ?? version;
  const notice = updateNotice(status);
  if (!current) return null;

  return (
    <span className="inline-flex items-center gap-1.5 text-[10.5px]">
      <span
        className={cn('font-mono text-muted-foreground', notice !== 'none' && notice !== 'checking' && 'hidden sm:inline')}
        title={t(locale, 'updates.current', { version: current })}
      >
        {shortVersion(current, status?.development)}
      </span>
      {notice === 'checking' && (
        <span title={t(locale, 'updates.checking')} className="inline-flex text-muted-foreground/70">
          <Spinner size="sm" />
          <span className="sr-only">{t(locale, 'updates.checking')}</span>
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
