import { t } from '@/shared/lib/i18n';
import type { KeptWorktreeDTO, Locale } from '@/shared/api/types';

/** Says which folders of an archived thread are still there, or null when none are. */
export function keptWorktreesNotice(kept: KeptWorktreeDTO[] | undefined, locale: Locale) {
  if (!kept?.length) return null;
  const lines = (['unsaved', 'in_use', 'failed'] as const).flatMap((reason) => {
    const branches = kept.filter((worktree) => worktree.reason === reason).map((worktree) => worktree.branch);
    return branches.length > 0 ? [t(locale, `archive.kept.${reason}`, { branches: branches.join(', ') })] : [];
  });
  return { title: t(locale, 'archive.kept.title'), description: [...lines, t(locale, 'archive.kept.hint')].join(' ') };
}
