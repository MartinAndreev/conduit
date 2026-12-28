import type { UpdateProgressDTO, UpdateStatusDTO } from '@/shared/api/types';

const BUSY_PHASES: UpdateProgressDTO['phase'][] = ['downloading', 'verifying', 'restarting'];

export function isUpdating(progress: UpdateProgressDTO | undefined): boolean {
  return Boolean(progress && BUSY_PHASES.includes(progress.phase));
}

/** `null` while the size is not known. */
export function downloadPercent({ downloaded, total }: UpdateProgressDTO): number | null {
  if (total <= 0) return null;
  return Math.min(100, Math.max(0, Math.floor((downloaded / total) * 100)));
}

/** A build from source has a long version with a commit, and "dev" is enough for the footer. */
export function shortVersion(version: string | undefined, development = false): string {
  if (!version) return '';
  return development || version.startsWith('0.0.0-dev') ? 'dev' : `v${version}`;
}

/** What the footer shows beside the version. */
export type UpdateNotice = 'none' | 'checking' | 'available' | 'updating' | 'ready' | 'failed';

export function updateNotice(status: UpdateStatusDTO | undefined): UpdateNotice {
  if (!status) return 'none';
  if (isUpdating(status.progress)) return 'updating';
  if (status.progress.phase === 'ready') return 'ready';
  if (status.progress.phase === 'failed') return 'failed';
  if (status.offer) return 'available';
  return status.checking ? 'checking' : 'none';
}
