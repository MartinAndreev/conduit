import { t } from '@/shared/lib/i18n';
import type { Locale, UpdateProgressDTO } from '@/shared/api/types';
import { downloadPercent } from '../model/updates';

export function progressText(progress: UpdateProgressDTO, locale: Locale): string {
  const percent = progress.phase === 'downloading' ? downloadPercent(progress) : null;
  const text = t(locale, `updates.phase.${progress.phase}`);
  return percent === null ? text : `${text} ${percent}%`;
}

/** The bar with its text. Only a download has a known length. */
export function UpdateProgress({ progress, locale }: { progress: UpdateProgressDTO; locale: Locale }) {
  const percent = progress.phase === 'downloading' ? downloadPercent(progress) : null;
  return (
    <div className="space-y-1.5">
      <div className="text-xs text-foreground">{progressText(progress, locale)}</div>
      <div
        role="progressbar"
        aria-label={t(locale, `updates.phase.${progress.phase}`)}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent ?? undefined}
        className="h-1.5 w-full overflow-hidden rounded-full bg-secondary"
      >
        <div
          className={percent === null ? 'h-full w-full animate-pulse bg-primary/60' : 'h-full rounded-full bg-primary transition-all'}
          style={percent === null ? undefined : { width: `${percent}%` }}
        />
      </div>
    </div>
  );
}
