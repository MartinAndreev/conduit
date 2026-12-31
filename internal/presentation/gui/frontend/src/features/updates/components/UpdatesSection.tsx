import { useState } from 'react';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { Spinner } from '@/shared/ui/spinner';
import { Switch } from '@/shared/ui/switch';
import { t } from '@/shared/lib/i18n';
import type { DaemonTransport } from '@/shared/api/http';
import type { Locale, UpdateStatusDTO } from '@/shared/api/types';
import { useUpdates } from '../hooks/useUpdates';
import { updateNotice } from '../model/updates';
import { news } from '../news';
import { NewsDialog } from './NewsDialog';
import { UpdateDialog } from './UpdateDialog';
import { progressText } from './UpdateProgress';

/** The part of Settings with the version, a check by hand and the switch for automatic checks. */
export function UpdatesSection({ transport, locale }: { transport: DaemonTransport; locale: Locale }) {
  const [open, setOpen] = useState(false);
  const [newsOpen, setNewsOpen] = useState(false);
  const { status, loadFailed, check, setAutomatic } = useUpdates(transport);
  const notice = updateNotice(status);
  const checking = check.isPending || Boolean(status?.checking);
  const canOpen = notice !== 'none' && notice !== 'checking';
  const openText =
    notice === 'available' ? 'updates.update' : notice === 'ready' ? 'updates.restartToUpdate' : 'updates.details';

  return (
    <section className="space-y-2">
      <h2 className="text-xs font-medium text-muted-foreground">{t(locale, 'updates.sectionTitle')}</h2>
      <div className="divide-y divide-border/70 rounded-xl border border-border bg-card">
        <div className="flex flex-col items-start gap-2.5 px-3.5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4 sm:px-4">
          <div className="min-w-0 space-y-0.5">
            <div className="break-words text-xs font-medium text-foreground">
              {status ? t(locale, 'updates.current', { version: status.current_version }) : t(locale, 'updates.sectionTitle')}
            </div>
            <div role="status" className="text-[11px] text-muted-foreground">
              {status && <StatusLine status={status} checking={checking} locale={locale} />}
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <Button size="sm" variant="ghost" onClick={() => setNewsOpen(true)}>
              {t(locale, 'updates.notes')}
            </Button>
            <Button size="sm" variant="outline" disabled={!status || checking || notice === 'updating' || notice === 'ready'} onClick={() => check.mutate()}>
              {checking && <Spinner size="sm" />}
              {t(locale, checking ? 'updates.checking' : 'updates.checkNow')}
            </Button>
            {canOpen && (
              <Button size="sm" onClick={() => setOpen(true)}>
                {t(locale, openText)}
              </Button>
            )}
          </div>
        </div>
        <div className="flex items-center justify-between gap-4 px-3.5 py-3 sm:px-4">
          <div className="min-w-0">
            <div className="text-xs font-medium text-foreground">{t(locale, 'updates.automatic')}</div>
            <div className="mt-0.5 text-[11px] text-muted-foreground">{t(locale, 'updates.automaticHint')}</div>
          </div>
          <Switch
            checked={status?.automatic ?? true}
            disabled={!status || setAutomatic.isPending}
            onCheckedChange={(automatic) => setAutomatic.mutate(automatic)}
            aria-label={t(locale, 'updates.automatic')}
          />
        </div>
      </div>
      {(loadFailed || check.isError) && <Callout tone="danger">{t(locale, 'updates.loadFailed')}</Callout>}
      {setAutomatic.isError && <Callout tone="danger">{t(locale, 'updates.saveFailed')}</Callout>}
      <NewsDialog open={newsOpen} onClose={() => setNewsOpen(false)} news={news} locale={locale} />
      <UpdateDialog open={open} onOpenChange={setOpen} transport={transport} locale={locale} />
    </section>
  );
}

function StatusLine({ status, checking, locale }: { status: UpdateStatusDTO; checking: boolean; locale: Locale }) {
  const notice = updateNotice(status);
  const checkedAt =
    status.checked_at && t(locale, 'updates.checkedAt', { time: new Date(status.checked_at).toLocaleString(locale) });
  if (notice === 'updating' || notice === 'ready') return <>{progressText(status.progress, locale)}</>;
  if (notice === 'failed') return <>{t(locale, `updates.problem.${status.progress.problem ?? 'internal'}`)}</>;
  if (checking) return <>{t(locale, 'updates.checking')}</>;
  const parts = [
    status.offer && t(locale, 'updates.available', { version: status.offer.version }),
    status.check_problem && t(locale, `updates.problem.${status.check_problem}`),
    !status.offer && !status.check_problem && t(locale, status.checked_at ? 'updates.upToDate' : 'updates.notChecked'),
    checkedAt,
  ];
  return <>{parts.filter(Boolean).join(' ')}</>;
}
