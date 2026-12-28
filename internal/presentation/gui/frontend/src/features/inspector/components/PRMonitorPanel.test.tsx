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
          matches_branch: true,
          pr: {
            id: '1',
            number: 42,
            repo: 'acme/app',
            title: 'Fix OAuth flow',
            state: 'open',
            draft: false,
            head_branch: 'feat/auth',
            head_sha: 'sha111',
            base_branch: 'main',
            has_conflicts: true,
            ci_state: 'failing',
            url: 'https://github.com/acme/app/pull/42',
          },
          ci: {
            repo: 'acme/app',
            ref: 'sha111',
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
        projectId="proj_1"
        threadId="thr_1"
        monitor={monitor}
        cachedPullRequests={[]}
        bots={bots}
        onForwardToBotChat={onForward}
        onReplyComment={onReply}
        onMergePRHuman={vi.fn()}
      />,
    );

    expect(screen.getByText(/Merge conflicts detected/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Resolve conflicts before merging/i })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Log/i }));
    expect(screen.getByText(/FAIL TestAuth: expected 200/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Fix/i }));
    expect(onForward).toHaveBeenCalledWith(expect.stringContaining('@coder'));
    expect(onForward).toHaveBeenCalledWith(expect.stringContaining('FAIL TestAuth: expected 200'));

    fireEvent.click(screen.getByRole('button', { name: /Send to @coder/i }));
    expect(onForward).toHaveBeenLastCalledWith(expect.stringContaining('internal/auth.go:55'));

    fireEvent.click(screen.getByRole('button', { name: 'Reply' }));
    fireEvent.change(screen.getByPlaceholderText(/Reply to @reviewer/i), {
      target: { value: 'Added nil guard' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Post Reply' }));
    await waitFor(() => {
      expect(onReply).toHaveBeenCalledWith('proj_1', 42, {
        thread_id: 'thr_1',
        comment_id: 'review:10',
        body: 'Added nil guard',
      });
    });
  });

  it('requires 2-step merge-intent + confirmation and surfaces merged:false as an error', async () => {
    const onPrepareIntent = vi.fn().mockResolvedValue({
      merge_token: 'tok_abc',
      provider: 'gitlab',
      repo: 'acme/app',
      number: 88,
      head_sha: 'sha_88',
      method: 'squash',
      expires_at: new Date(Date.now() + 60_000).toISOString(),
    });
    const onMerge = vi.fn().mockResolvedValue({ merged: false, message: 'Branch protection blocked merge' });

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
          matches_branch: true,
          comments_error: 'GitLab rate limit 429',
          pr: {
            id: '2',
            number: 88,
            repo: 'acme/app',
            title: 'Ready MR',
            state: 'open',
            draft: false,
            head_branch: 'feat/ready',
            head_sha: 'sha_88',
            base_branch: 'main',
            has_conflicts: false,
            ci_state: 'passing',
          },
          ci: { repo: 'acme/app', ref: 'sha_88', overall: 'passing', checks: [] },
          comments: [],
        },
        {
          provider: 'gitlab',
          unresolved_review_count: 0,
          matches_branch: true,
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

    render(
      <PRMonitorPanel
        projectId="proj_1"
        threadId="thr_1"
        monitor={monitor}
        cachedPullRequests={[]}
        bots={bots}
        onPrepareMergeIntent={onPrepareIntent}
        onMergePRHuman={onMerge}
      />,
    );

    // Failed review comment load on #88 shows error; only Draft MR #89 shows "No review comments yet"
    expect(screen.getByText(/Failed to load review comments: GitLab rate limit 429/i)).toBeInTheDocument();
    expect(screen.getAllByText(/No review comments yet/i)).toHaveLength(1);

    // Draft MR has no merge button; open MR #88 prepares intent first
    expect(screen.queryByRole('button', { name: /Merge PR #89/i })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Merge PR #88/i }));
    await waitFor(() => {
      expect(onPrepareIntent).toHaveBeenCalledWith('proj_1', 88, {
        thread_id: 'thr_1',
        worktree_id: undefined,
        method: 'squash',
        expected_head_sha: 'sha_88',
      });
    });
    expect(onMerge).not.toHaveBeenCalled();

    fireEvent.click(await screen.findByRole('button', { name: /Confirm Merge/i }));
    await waitFor(() => {
      expect(onMerge).toHaveBeenCalledWith('proj_1', 88, {
        thread_id: 'thr_1',
        worktree_id: undefined,
        method: 'squash',
        expected_head_sha: 'sha_88',
        merge_token: 'tok_abc',
        confirm_human: true,
      });
    });

    // merged:false MUST surface the remote message and never display a false "Merged #88" notice
    expect(await screen.findByText(/Branch protection blocked merge/i)).toBeInTheDocument();
    expect(screen.queryByText(/Merged #88/i)).not.toBeInTheDocument();
  });

  it('resets edit form and staged merge confirmation when switching projects', async () => {
    const onCreateOrUpdate = vi.fn().mockResolvedValue({});
    const monitorA: PRMonitorViewDTO = {
      project_id: 'proj_a',
      thread_id: 'thr_a',
      remote: { plugin_id: 'conduit.github', provider_name: 'github', host: 'github.com', repo: 'acme/alpha' },
      active_branch: 'feat/a',
      base_branch: 'main',
      auth_required: false,
      synced_at: new Date().toISOString(),
      pull_requests: [
        {
          provider: 'github',
          unresolved_review_count: 0,
          matches_branch: true,
          pr: {
            id: '42',
            number: 42,
            repo: 'acme/alpha',
            title: 'Alpha PR',
            body: 'Alpha body',
            state: 'open',
            draft: false,
            head_branch: 'feat/a',
            head_sha: 'sha_a',
            base_branch: 'main',
            has_conflicts: false,
          },
          ci: { repo: 'acme/alpha', ref: 'sha_a', overall: 'passing', checks: [] },
          comments: [],
        },
      ],
    };

    const monitorB: PRMonitorViewDTO = {
      project_id: 'proj_b',
      thread_id: 'thr_b',
      remote: { plugin_id: 'conduit.github', provider_name: 'github', host: 'github.com', repo: 'acme/beta' },
      active_branch: 'feat/b',
      base_branch: 'main',
      auth_required: false,
      synced_at: new Date().toISOString(),
      pull_requests: [
        {
          provider: 'github',
          unresolved_review_count: 0,
          matches_branch: true,
          pr: {
            id: '42',
            number: 42,
            repo: 'acme/beta',
            title: 'Beta PR',
            state: 'open',
            draft: false,
            head_branch: 'feat/b',
            head_sha: 'sha_b',
            base_branch: 'main',
            has_conflicts: false,
          },
          ci: { repo: 'acme/beta', ref: 'sha_b', overall: 'passing', checks: [] },
          comments: [],
        },
      ],
    };

    const { rerender } = render(
      <PRMonitorPanel
        projectId="proj_a"
        threadId="thr_a"
        monitor={monitorA}
        cachedPullRequests={[]}
        bots={bots}
        onCreateOrUpdatePR={onCreateOrUpdate}
        onMergePRHuman={vi.fn()}
      />,
    );

    // Open Edit form AND stage merge confirmation on Project A PR #42
    fireEvent.click(screen.getByRole('button', { name: /Edit PR #42/i }));
    expect(screen.getByDisplayValue('Alpha PR')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Merge PR #42/i }));
    expect(await screen.findByRole('button', { name: /Confirm Merge/i })).toBeInTheDocument();

    // Switch to Project B (even with an intervening null loading state)
    rerender(
      <PRMonitorPanel
        projectId="proj_b"
        threadId="thr_b"
        monitor={null}
        cachedPullRequests={[]}
        bots={bots}
        onCreateOrUpdatePR={onCreateOrUpdate}
        onMergePRHuman={vi.fn()}
      />,
    );
    rerender(
      <PRMonitorPanel
        projectId="proj_b"
        threadId="thr_b"
        monitor={monitorB}
        cachedPullRequests={[]}
        bots={bots}
        onCreateOrUpdatePR={onCreateOrUpdate}
        onMergePRHuman={vi.fn()}
      />,
    );

    // Project A's edit form and merge confirmation MUST be completely cleared!
    expect(screen.queryByDisplayValue('Alpha PR')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Confirm Merge/i })).not.toBeInTheDocument();
    expect(onCreateOrUpdate).not.toHaveBeenCalled();
  });

  it('allows vertical resizing on PR description textarea and autofills title & body via Assistant button', async () => {
    const onGeneratePRDraft = vi.fn().mockResolvedValue({
      title: 'fix(bank): stop paid invoice rematch (DEVEURO-647)',
      body: '## Summary\n- Stops rematching already paid invoices.',
      model_id: 'claude-haiku-4-5',
    });

    const monitor: PRMonitorViewDTO = {
      project_id: 'proj_1',
      thread_id: 'thr_1',
      active_branch: 'conduit/deveuro-647',
      base_branch: 'dev',
      auth_required: false,
      synced_at: new Date().toISOString(),
      remote: { plugin_id: 'conduit.github', provider_name: 'github', host: 'github.com', repo: 'acme/app' },
      pull_requests: [],
    };

    render(
      <PRMonitorPanel
        projectId="proj_1"
        threadId="thr_1"
        monitor={monitor}
        cachedPullRequests={[]}
        bots={bots}
        onCreateOrUpdatePR={vi.fn()}
        onGeneratePRDraft={onGeneratePRDraft}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Create pull request/i }));

    const bodyArea = screen.getByPlaceholderText(/Summary & verification notes/i);
    expect(bodyArea.className).toContain('resize-y');

    fireEvent.click(screen.getByRole('button', { name: /Autofill PR title and description with Assistant/i }));

    await waitFor(() => {
      expect(screen.getByDisplayValue('fix(bank): stop paid invoice rematch (DEVEURO-647)')).toBeInTheDocument();
    });
    expect(screen.getByDisplayValue(/Stops rematching already paid invoices/)).toBeInTheDocument();
    expect(onGeneratePRDraft).toHaveBeenCalledWith(
      'proj_1',
      expect.objectContaining({
        thread_id: 'thr_1',
        head_branch: 'conduit/deveuro-647',
        base_branch: 'dev',
      }),
    );
  });

  it('renders GitHub bot review comments with clean Markdown, severity badges, and collapsible details instead of raw HTML', () => {
    const monitor: PRMonitorViewDTO = {
      project_id: 'proj_1',
      thread_id: 'thr_1',
      active_branch: 'conduit/deveuro-647',
      base_branch: 'dev',
      auth_required: false,
      synced_at: new Date().toISOString(),
      remote: { plugin_id: 'conduit.github', provider_name: 'github', host: 'github.com', repo: 'acme/app' },
      pull_requests: [
        {
          provider: 'github',
          matches_branch: true,
          unresolved_review_count: 1,
          pr: {
            id: '229',
            number: 229,
            repo: 'acme/app',
            title: 'fix(bank): stop paid invoice rematch',
            state: 'open',
            draft: false,
            head_branch: 'conduit/deveuro-647',
            base_branch: 'dev',
            has_conflicts: false,
            url: 'https://github.com/acme/app/pull/229',
          },
          ci: { repo: 'acme/app', ref: 'abc', overall: 'passing', checks: [] },
          comments: [
            {
              id: 'c_greptile',
              author: 'greptile-apps[bot]',
              path: 'lib/BankStatements/Email/Services/BankEmailProcessor.php',
              line: 142,
              created_at: new Date().toISOString(),
              body: '<a href=""><img alt="P1" src="https://example.com/p1.svg" align="top"></a> **Confirmed invoices stay open**\n\nFor `ф-ра 123`, auto-close rejects.\n\n<details><summary>Prompt for AI</summary>Check line 142.</details>',
            },
          ],
        },
      ],
    };

    render(
      <PRMonitorPanel
        projectId="proj_1"
        threadId="thr_1"
        monitor={monitor}
        cachedPullRequests={[]}
        bots={bots}
      />,
    );

    // PR title is a clickable external link to GitHub/GitLab.
    const prLink = screen.getByRole('link', { name: 'fix(bank): stop paid invoice rematch' });
    expect(prLink).toHaveAttribute('href', 'https://github.com/acme/app/pull/229');

    // Raw HTML tags must not be displayed verbatim.
    expect(screen.queryByText(/<img/i)).not.toBeInTheDocument();
    expect(screen.getByText('P1')).toBeInTheDocument();
    expect(screen.getByText('Confirmed invoices stay open')).toBeInTheDocument();
    expect(screen.getByText('ф-ра 123')).toBeInTheDocument();
    expect(screen.getByText('lib/BankStatements/Email/Services/BankEmailProcessor.php:142')).toBeInTheDocument();

    // Collapsible details section expands on click.
    expect(screen.queryByText('Check line 142.')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Prompt for AI/i }));
    expect(screen.getByText('Check line 142.')).toBeInTheDocument();
  });
});
