import type { Locale, PluginRuntimeSnapshotDTO, PluginUpdateCheckDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { Spinner } from '@/shared/ui/spinner';
import { availableUpdate, installProblem, releaseLabel } from '../model/installer';
import { PluginProblemNote } from './PluginProblemNote';

export interface PluginUpdateNoteProps {
  plugin: PluginRuntimeSnapshotDTO;
  locale: Locale;
  /** From the last time the user checked for updates. */
  check?: PluginUpdateCheckDTO;
  disabled?: boolean;
  updating?: boolean;
  onUpdate: () => void;
  onReview: () => void;
  onDiscard: () => void;
}

/** Shows an update that waits, one that can be installed, or why the check failed. */
export function PluginUpdateNote({ plugin, locale, check, disabled = false, updating = false, onUpdate, onReview, onDiscard }: PluginUpdateNoteProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const waiting = plugin.waiting_update;
  if (waiting) {
    return (
      <Callout
        tone="warning"
        action={
          <div className="flex gap-1.5">
            <Button size="sm" variant="outline" onClick={onReview} disabled={disabled}>
              {text('review')}
            </Button>
            <Button size="sm" variant="ghost" onClick={onDiscard} disabled={disabled}>
              {text('updates.discard')}
            </Button>
          </div>
        }
      >
        {text('updates.waiting', { version: waiting.manifest.version, current: plugin.version })}
      </Callout>
    );
  }
  const latest = availableUpdate(plugin, check);
  if (check && latest) {
    return (
      <Callout
        action={
          <Button size="sm" onClick={onUpdate} disabled={disabled} aria-label={`${text('updates.update')} ${plugin.name}`}>
            {updating && <Spinner size="sm" />}
            {text('updates.update')}
          </Button>
        }
      >
        {text('updates.available', { from: releaseLabel(check.current), to: releaseLabel(latest) })}
        {check.tag_moved && <p className="mt-1">{text('risk.tagMoved', { tag: latest.tag ?? '' })}</p>}
      </Callout>
    );
  }
  if (check?.state === 'failed') return <PluginProblemNote problem={installProblem(locale, check.code, check.detail)} />;
  return null;
}
