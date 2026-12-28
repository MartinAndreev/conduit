import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import {
  Dialog,
  DialogCloseButton,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Markdown } from '@/shared/ui/markdown';
import { Spinner } from '@/shared/ui/spinner';
import { t } from '@/shared/lib/i18n';
import { openExternalURL } from '@/shared/lib/openExternal';
import type { DaemonTransport } from '@/shared/api/http';
import type { Locale, UpdateStatusDTO } from '@/shared/api/types';
import { useUpdates } from '../hooks/useUpdates';
import { isUpdating, shortVersion } from '../model/updates';
import { UpdateProgress } from './UpdateProgress';

export interface UpdateDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  transport: DaemonTransport;
  locale: Locale;
}

export function UpdateDialog({ open, onOpenChange, transport, locale }: UpdateDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent size="lg" className="overflow-hidden">
        <UpdateDialogBody transport={transport} locale={locale} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

function UpdateDialogBody({
  transport,
  locale,
  onClose,
}: {
  transport: DaemonTransport;
  locale: Locale;
  onClose: () => void;
}) {
  const { status, check, install } = useUpdates(transport, true);
  const text = (key: string, values?: Record<string, string | number>) => t(locale, `updates.${key}`, values);
  const offer = status?.offer;
  const updating = isUpdating(status?.progress);
  const checking = check.isPending || Boolean(status?.checking);
  const failed = status?.progress.phase === 'failed';

  return (
    <>
      <DialogHeader>
        <DialogTitle>{text('title')}</DialogTitle>
        <DialogCloseButton label={text('close')} />
      </DialogHeader>
      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto px-5 py-4">
        <DialogDescription>
          {offer
            ? text('fromTo', { from: shortVersion(status?.current_version, status?.development), to: `v${offer.version}` })
            : text('current', { version: shortVersion(status?.current_version, status?.development) })}
        </DialogDescription>
        {failed && status && <FailedNote progress={status.progress} locale={locale} />}
        {install.isError && <Callout tone="danger">{text('startFailed')}</Callout>}
        {!offer && !checking && status?.check_problem && (
          <Callout tone="warning">{text(`problem.${status.check_problem}`)}</Callout>
        )}
        {offer && (
          <section aria-label={text('notes')} className="space-y-1.5">
            <h3 className="text-xs font-medium text-muted-foreground">{text('notes')}</h3>
            <div className="max-h-64 overflow-y-auto break-words rounded-lg border border-border bg-background/60 px-3 py-2.5">
              {offer.notes.trim() ? (
                <Markdown variant="document" content={offer.notes} onOpenLink={openExternalURL} />
              ) : (
                <p className="text-xs text-muted-foreground">{text('noNotes')}</p>
              )}
            </div>
          </section>
        )}
        {status && updating && <UpdateProgress progress={status.progress} locale={locale} />}
        {status && offer && !updating && <BeforeUpdate status={status} locale={locale} />}
      </div>
      <DialogFooter className="flex-wrap border-t border-border px-5 py-3">
        <Button variant="ghost" onClick={onClose}>
          {text(offer && !updating ? 'later' : 'close')}
        </Button>
        {offer?.manual_reason && !updating && (
          <Button onClick={() => openExternalURL(offer.page_url)}>{text('openPage')}</Button>
        )}
        {offer && !offer.manual_reason && !updating && (
          <Button onClick={() => install.mutate(offer.version)} disabled={install.isPending}>
            {install.isPending && <Spinner />}
            {text(failed ? 'retry' : 'install')}
          </Button>
        )}
        {!offer && !updating && (
          <Button onClick={() => check.mutate()} disabled={checking}>
            {checking && <Spinner />}
            {text(checking ? 'checking' : 'checkNow')}
          </Button>
        )}
      </DialogFooter>
    </>
  );
}

function FailedNote({ progress, locale }: { progress: UpdateStatusDTO['progress']; locale: Locale }) {
  return (
    <Callout tone="danger" title={t(locale, 'updates.failed')}>
      <p>{t(locale, `updates.problem.${progress.problem ?? 'internal'}`)}</p>
      <p>{t(locale, 'updates.oldStays')}</p>
      {progress.detail && <p className="pt-1 font-mono text-[10px]">{progress.detail}</p>}
    </Callout>
  );
}

/** Why Conduit can't do it, or what stops when it does. */
function BeforeUpdate({ status, locale }: { status: UpdateStatusDTO; locale: Locale }) {
  const reason = status.offer?.manual_reason;
  if (reason) {
    return <Callout title={t(locale, 'updates.manual')}>{t(locale, `updates.manual.${reason}`)}</Callout>;
  }
  return (
    <>
      {(status.running_turns > 0 || status.open_terminals > 0) && (
        <Callout tone="warning" title={t(locale, 'updates.willStop')}>
          <ul>
            {status.running_turns > 0 && <li>{t(locale, 'updates.agents', { count: status.running_turns })}</li>}
            {status.open_terminals > 0 && <li>{t(locale, 'updates.terminals', { count: status.open_terminals })}</li>}
          </ul>
        </Callout>
      )}
      <p className="text-[11px] text-muted-foreground">{t(locale, 'updates.restartHint')}</p>
    </>
  );
}
