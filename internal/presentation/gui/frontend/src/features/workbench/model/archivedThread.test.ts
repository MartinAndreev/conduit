import { describe, expect, it } from 'vitest';
import type { KeptWorktreeDTO } from '@/shared/api/types';
import { keptWorktreesNotice } from './archivedThread';

const kept = (branch: string, reason: KeptWorktreeDTO['reason']): KeptWorktreeDTO => ({
  worktree_id: branch,
  branch,
  path: `/worktrees/${branch}`,
  reason,
});

describe('keptWorktreesNotice', () => {
  it('says nothing when every folder is gone', () => {
    expect(keptWorktreesNotice(undefined, 'en')).toBeNull();
    expect(keptWorktreesNotice([], 'en')).toBeNull();
  });

  it('names the branches by reason and leaves out folders that stay only for another one', () => {
    const notice = keptWorktreesNotice(
      [kept('coder', 'unsaved'), kept('tester', 'unsaved'), kept('reviewer', 'in_use'), kept('thread', 'child_kept')],
      'en',
    );
    expect(notice?.title).toBe('Thread archived, but not all folders were deleted');
    expect(notice?.description).toContain('Work that is not on a branch yet: coder, tester.');
    expect(notice?.description).toContain('A bot is still working: reviewer.');
    expect(notice?.description).not.toContain('thread');
  });

  it('speaks Bulgarian', () => {
    expect(keptWorktreesNotice([kept('coder', 'failed')], 'bg')?.description).toContain('Не можаха да се изтрият: coder.');
  });
});
