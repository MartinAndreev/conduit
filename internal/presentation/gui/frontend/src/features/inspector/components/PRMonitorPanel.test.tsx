import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { PRMonitorPanel } from './PRMonitorPanel';
import type { EffectiveBotProfile, PRMonitorViewDTO } from '@/shared/api/types';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class ResizeObserver {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

const bots: EffectiveBotProfile[] = [
  {
    id: 'coder',
    name: 'Coder',
    handle: '@coder',
    role: 'coder',
    avatar: 'CD',
    enabled: true,
    soul: '',
    primary_source: 'builtin',
    has_repo_override: false,
    effective_capabilities: [],
    workspace_writable: true,
  },
];

describe('PRMonitorPanel', () => {
  it('renders conflict + failed CI log + review comments and forwards to bot with 1 click', async () => {
    const onForward = vi.fn();
    const onReply = vi.fn().mockResolvedValue({});

    const monitor: PRMonitorViewDTO = {
      project_id: 'proj_1',
      thread_id: 'thr_1',
      remote: { plugin_id: 'conduit.github', provider_name: 'github', host: 'github.com', repo: 'acme/app' },
      active_branch: 'feat/auth',
      base_branch: 'main',
      auth_required: false,
      synced_at: new Date().toISOString(),
      pull_requests: [
        {
          provider: 'github',
          unresolved_review_count: 1,
          pr: {
            id: '1',
            number: 42,
            repo: 'acme/app',
            title: 'Fix OAuth flow',
            state: 'open',
            draft: false,
            head_branch: 'feat/auth',
            base_branch: 'main',
            has_conflicts: true,
            ci_state: 'failing',
            url: 'https://github.com/acme/app/pull/42',
          },
          ci: {
            repo: 'acme/app',
            ref: 'abc123',
            overall: 'failing',
            checks: [
              {
                name: 'Go Tests',
                status: 'completed',
                conclusion: 'failure',
                log_excerpt: 'FAIL TestAuth: expected 200',
              },
            ],
          },
          comments: [
            {
              id: 'review:10',
              discussion_id: 'review:10',
              author: 'reviewer',
              path: 'internal/auth.go',
              line: 55,
              body: 'Guard against nil token',
              created_at: new Date().toISOString(),
            },
          ],
        },
      ],
    };

    render(
      <PRMonitorPanel
        monitor={monitor}
        cachedPullRequests={[]}
        bots={bots}
        onForwardToBotChat={onForward}
        onReplyComment={onReply}
        onMergePRHuman={vi.fn()}
      />,
    );

    // Conflict banner + merge button disabled when conflicts exist
    expect(screen.getByText(/Merge conflicts detected/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Resolve conflicts before merging/i })).toBeDisabled();

    // Expand CI log and forward failure to bot
    fireEvent.click(screen.getByRole('button', { name: /Log/i }));
    expect(screen.getByText(/FAIL TestAuth: expected 200/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Fix/i }));
    expect(onForward).toHaveBeenCalledWith(expect.stringContaining('@coder'));
    expect(onForward).toHaveBeenCalledWith(expect.stringContaining('FAIL TestAuth: expected 200'));

    // Forward review comment to bot
    fireEvent.click(screen.getByRole('button', { name: /Send to @coder/i }));
    expect(onForward).toHaveBeenLastCalledWith(expect.stringContaining('internal/auth.go:55'));

    // Reply to review comment
    fireEvent.click(screen.getByRole('button', { name: 'Reply' }));
    fireEvent.change(screen.getByPlaceholderText(/Reply to @reviewer/i), {
      target: { value: 'Added nil guard' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Post Reply' }));
    await waitFor(() => {
      expect(onReply).toHaveBeenCalledWith(42, {
        thread_id: 'thr_1',
        comment_id: 'review:10',
        body: 'Added nil guard',
      });
    });
  });

  it('requires explicit 2-step human confirmation before merging an open PR', async () => {
    const onMerge = vi.fn().mockResolvedValue({ merged: true });
    const monitor: PRMonitorViewDTO = {
      project_id: 'proj_1',
      thread_id: 'thr_1',
      remote: { plugin_id: 'conduit.gitlab', provider_name: 'gitlab', host: 'gitlab.com', repo: 'acme/app' },
      active_branch: 'feat/ready',
      base_branch: 'main',
      auth_required: false,
      synced_at: new Date().toISOString(),
      pull_requests: [
        {
          provider: 'gitlab',
          unresolved_review_count: 0,
          pr: {
            id: '2',
            number: 88,
            repo: 'acme/app',
            title: 'Ready MR',
            state: 'open',
            draft: false,
            head_branch: 'feat/ready',
            base_branch: 'main',
            has_conflicts: false,
            ci_state: 'passing',
          },
          ci: { repo: 'acme/app', ref: 'sha1', overall: 'passing', checks: [] },
          comments: [],
        },
        {
          provider: 'gitlab',
          unresolved_review_count: 0,
          pr: {
            id: '3',
            number: 89,
            repo: 'acme/app',
            title: 'Draft MR',
            state: 'draft',
            draft: true,
            head_branch: 'feat/wip',
            base_branch: 'main',
            has_conflicts: false,
            ci_state: 'pending',
          },
          ci: { repo: 'acme/app', ref: 'sha2', overall: 'pending', checks: [] },
          comments: [],
        },
      ],
    };

    render(<PRMonitorPanel monitor={monitor} cachedPullRequests={[]} bots={bots} onMergePRHuman={onMerge} />);

    // Draft MR has no merge button; open MR #88 has one
    expect(screen.queryByRole('button', { name: /Merge PR #89/i })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Merge PR #88/i }));
    expect(onMerge).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: /Confirm Merge/i }));
    await waitFor(() => {
      expect(onMerge).toHaveBeenCalledWith(88, {
        thread_id: 'thr_1',
        worktree_id: undefined,
        method: 'squash',
        confirm_human: true,
      });
    });
  });
});
