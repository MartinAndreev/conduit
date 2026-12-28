import {
  AlertTriangle,
  Bot,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  ExternalLink,
  GitBranch,
  GitMerge,
  GitPullRequest,
  KeyRound,
  Loader2,
  MessageSquare,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  ShieldCheck,
  Sparkles,
  Terminal,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input, Textarea } from '@/shared/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { openExternalURL } from '@/shared/lib/openExternal';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import type {
  CICheckDTO,
  CreateOrUpdatePRPayload,
  EffectiveBotProfile,
  GeneratePRDraftDTO,
  GeneratePRDraftPayload,
  HumanMergeIntentDTO,
  HumanMergePRPayload,
  MergeIntentPayload,
  MergePRResultDTO,
  PRMonitorViewDTO,
  PullRequestDetailDTO,
  PullRequestDTO,
  ReplyPRCommentPayload,
  ReviewCommentDTO,
} from '@/shared/api/types';
import {
  buildStagedMerge,
  prIdentityKey,
  usePRMonitorUIState,
  type MergeMethod,
} from '../hooks/usePRMonitorUIState';
import { PRCommentBody } from './PRCommentBody';

export interface PRMonitorPanelProps {
  projectId?: string;
  threadId?: string;
  worktreeId?: string;
  monitor: PRMonitorViewDTO | null;
  cachedPullRequests: PullRequestDTO[];
  loading?: boolean;
  error?: string | null;
  bots?: EffectiveBotProfile[];
  onRefresh?: () => void;
  onCreateOrUpdatePR?: (targetProjectId: string, payload: CreateOrUpdatePRPayload) => Promise<unknown>;
  onGeneratePRDraft?: (targetProjectId: string, payload: GeneratePRDraftPayload) => Promise<GeneratePRDraftDTO>;
  onReplyComment?: (targetProjectId: string, number: number, payload: ReplyPRCommentPayload) => Promise<unknown>;
  onPrepareMergeIntent?: (
    targetProjectId: string,
    number: number,
    payload: MergeIntentPayload,
  ) => Promise<HumanMergeIntentDTO>;
  onMergePRHuman?: (
    targetProjectId: string,
    number: number,
    payload: HumanMergePRPayload,
  ) => Promise<MergePRResultDTO>;
  onForwardToBotChat?: (prompt: string) => void;
  onOpenCredentialsSettings?: () => void;
}

export function formatReviewCommentForBot(
  botHandle: string,
  detail: PullRequestDetailDTO,
  comment: ReviewCommentDTO,
): string {
  const mention = botHandle ? `${botHandle} ` : '';
  const loc = comment.path ? (comment.line ? ` (${comment.path}:${comment.line})` : ` (${comment.path})`) : '';
  const lines = [
    `${mention}Please address this PR #${detail.pr.number} review comment${loc}:`,
    `> **@${comment.author}**: ${comment.body}`,
  ];
  if (comment.url || detail.pr.url) {
    lines.push(`Link: ${comment.url || detail.pr.url}`);
  }
  return lines.join('\n');
}

export function formatCIFailureForBot(
  botHandle: string,
  detail: PullRequestDetailDTO,
  check: CICheckDTO,
): string {
  const mention = botHandle ? `${botHandle} ` : '';
  const lines = [
    `${mention}Please investigate and fix failing CI check **${check.name}** on PR #${detail.pr.number} (\`${detail.pr.head_branch}\`):`,
  ];
  if (check.details_url) {
    lines.push(`Details: ${check.details_url}`);
  }
  if (check.log_excerpt) {
    lines.push('', '```text', check.log_excerpt, '```');
  }
  return lines.join('\n');
}

export function formatConflictForBot(botHandle: string, detail: PullRequestDetailDTO): string {
  const mention = botHandle ? `${botHandle} ` : '';
  return [
    `${mention}PR #${detail.pr.number} (\`${detail.pr.head_branch}\` → \`${detail.pr.base_branch}\`) has merge conflicts.`,
    'Please rebase/merge the base branch in this worktree, resolve conflicts cleanly, and re-run tests.',
  ].join('\n');
}

export function PRMonitorPanel({
  projectId,
  threadId,
  worktreeId,
  monitor,
  cachedPullRequests,
  loading = false,
  error = null,
  bots = [],
  onRefresh,
  onCreateOrUpdatePR,
  onGeneratePRDraft,
  onReplyComment,
  onPrepareMergeIntent,
  onMergePRHuman,
  onForwardToBotChat,
  onOpenCredentialsSettings,
}: PRMonitorPanelProps) {
  const enabledBots = bots.filter((b) => b.enabled);
  const defaultBotHandle = enabledBots.find((b) => b.role === 'coder')?.handle ?? enabledBots[0]?.handle ?? '';

  const resolvedProjectId = projectId ?? monitor?.project_id ?? '';
  const resolvedThreadId = threadId ?? monitor?.thread_id;
  const resolvedWorktreeId = worktreeId ?? monitor?.worktree_id;
  const contextKey = `${resolvedProjectId}|${resolvedThreadId ?? ''}|${resolvedWorktreeId ?? ''}|${monitor?.remote?.repo ?? ''}`;

  const { state, dispatch, isCurrentContext } = usePRMonitorUIState(contextKey, defaultBotHandle);
  const effectiveBotHandle = state.targetBotHandle || defaultBotHandle;

  const openCreateForm = () => {
    if (!resolvedProjectId) return;
    dispatch({
      type: 'open_form',
      draft: {
        targetProjectId: resolvedProjectId,
        targetThreadId: resolvedThreadId,
        targetWorktreeId: resolvedWorktreeId,
        title: '',
        body: '',
        headBranch: monitor?.active_branch ?? '',
        baseBranch: monitor?.base_branch ?? 'main',
        draft: false,
      },
    });
  };

  const openEditForm = (detail: PullRequestDetailDTO) => {
    if (!resolvedProjectId) return;
    dispatch({
      type: 'open_form',
      draft: {
        targetProjectId: resolvedProjectId,
        targetThreadId: resolvedThreadId,
        targetWorktreeId: resolvedWorktreeId,
        number: detail.pr.number,
        title: detail.pr.title,
        body: detail.pr.body ?? '',
        headBranch: detail.pr.head_branch,
        baseBranch: detail.pr.base_branch,
        draft: detail.pr.draft,
      },
    });
  };

  const handleGenerateDraft = async () => {
    const form = state.form;
    if (!onGeneratePRDraft || !form || state.formGenerating || state.formSubmitting) return;
    if (form.targetProjectId !== resolvedProjectId) {
      dispatch({ type: 'reset_context' });
      return;
    }
    const capturedKey = contextKey;
    dispatch({ type: 'set_form_generating', generating: true });
    dispatch({ type: 'set_feedback', error: null, notice: null });
    try {
      const draft = await onGeneratePRDraft(form.targetProjectId, {
        thread_id: form.targetThreadId,
        worktree_id: form.targetWorktreeId,
        head_branch: form.headBranch.trim() || undefined,
        base_branch: form.baseBranch.trim() || undefined,
        current_title: form.title.trim() || undefined,
        current_body: form.body.trim() || undefined,
      });
      if (!isCurrentContext(capturedKey)) return;
      dispatch({
        type: 'update_form',
        patch: {
          ...(draft.title?.trim() ? { title: draft.title.trim() } : {}),
          ...(draft.body?.trim() ? { body: draft.body.trim() } : {}),
        },
      });
      dispatch({
        type: 'set_feedback',
        error: null,
        notice: draft.model_id ? `Autofilled with Assistant (${draft.model_id})` : 'Autofilled with Assistant',
      });
    } catch (err) {
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'set_feedback', error: err instanceof Error ? err.message : String(err), notice: null });
    } finally {
      if (isCurrentContext(capturedKey)) {
        dispatch({ type: 'set_form_generating', generating: false });
      }
    }
  };

  const handleSubmitForm = async (e: React.FormEvent) => {
    e.preventDefault();
    const form = state.form;
    if (!onCreateOrUpdatePR || !form || !form.title.trim()) return;
    if (form.targetProjectId !== resolvedProjectId) {
      dispatch({ type: 'reset_context' });
      return;
    }
    const capturedKey = contextKey;
    dispatch({ type: 'set_form_submitting', submitting: true });
    dispatch({ type: 'set_feedback', error: null, notice: null });
    try {
      await onCreateOrUpdatePR(form.targetProjectId, {
        thread_id: form.targetThreadId,
        worktree_id: form.targetWorktreeId,
        number: form.number,
        title: form.title.trim(),
        body: form.body,
        head_branch: form.headBranch.trim() || undefined,
        base_branch: form.baseBranch.trim() || undefined,
        draft: form.draft,
      });
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'close_form' });
      dispatch({
        type: 'set_feedback',
        error: null,
        notice: form.number ? `Updated PR #${form.number}` : 'Pull request created',
      });
    } catch (err) {
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'set_form_submitting', submitting: false });
      dispatch({ type: 'set_feedback', error: err instanceof Error ? err.message : String(err), notice: null });
    }
  };

  const handleSendReply = async (prNumber: number, commentId?: string) => {
    if (!onReplyComment || !state.replyDraft.trim() || !state.replyTargetProjectId) return;
    if (state.replyTargetProjectId !== resolvedProjectId) {
      dispatch({ type: 'reset_context' });
      return;
    }
    const capturedKey = contextKey;
    dispatch({ type: 'set_reply_submitting', submitting: true });
    dispatch({ type: 'set_feedback', error: null, notice: null });
    try {
      await onReplyComment(state.replyTargetProjectId, prNumber, {
        thread_id: resolvedThreadId,
        comment_id: commentId,
        body: state.replyDraft.trim(),
      });
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'close_reply' });
      dispatch({ type: 'set_feedback', error: null, notice: `Posted comment on #${prNumber}` });
    } catch (err) {
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'set_reply_submitting', submitting: false });
      dispatch({ type: 'set_feedback', error: err instanceof Error ? err.message : String(err), notice: null });
    }
  };

  const handleStartHumanMerge = async (detail: PullRequestDetailDTO, prKey: string) => {
    if (!resolvedProjectId) return;
    const method: MergeMethod = state.mergeMethodByKey[prKey] ?? 'squash';
    const capturedKey = contextKey;
    dispatch({ type: 'set_feedback', error: null, notice: null });

    if (onPrepareMergeIntent) {
      dispatch({ type: 'set_preparing_merge', key: prKey });
      try {
        const intent = await onPrepareMergeIntent(resolvedProjectId, detail.pr.number, {
          thread_id: resolvedThreadId,
          worktree_id: resolvedWorktreeId,
          method,
          expected_head_sha: detail.pr.head_sha,
        });
        if (!isCurrentContext(capturedKey)) return;
        dispatch({
          type: 'stage_merge',
          staged: buildStagedMerge(resolvedProjectId, resolvedThreadId, resolvedWorktreeId, detail, intent),
        });
      } catch (err) {
        if (!isCurrentContext(capturedKey)) return;
        dispatch({ type: 'set_preparing_merge', key: null });
        dispatch({ type: 'set_feedback', error: err instanceof Error ? err.message : String(err), notice: null });
      }
      return;
    }

    // Fallback for isolated storybook/unit tests that pass only onMergePRHuman.
    dispatch({
      type: 'stage_merge',
      staged: {
        targetProjectId: resolvedProjectId,
        targetThreadId: resolvedThreadId,
        targetWorktreeId: resolvedWorktreeId,
        provider: detail.provider,
        repo: detail.pr.repo,
        number: detail.pr.number,
        headSha: detail.pr.head_sha ?? '',
        method,
        mergeToken: 'local-test-intent',
      },
    });
  };

  const handleConfirmHumanMerge = async (prKey: string) => {
    const staged = state.stagedMerge;
    if (!onMergePRHuman || !staged) return;
    if (staged.targetProjectId !== resolvedProjectId) {
      dispatch({ type: 'reset_context' });
      return;
    }
    const capturedKey = contextKey;
    dispatch({ type: 'set_merging', key: prKey });
    dispatch({ type: 'set_feedback', error: null, notice: null });
    try {
      const result = await onMergePRHuman(staged.targetProjectId, staged.number, {
        thread_id: staged.targetThreadId,
        worktree_id: staged.targetWorktreeId,
        method: staged.method,
        expected_head_sha: staged.headSha || undefined,
        merge_token: staged.mergeToken,
        confirm_human: true,
      });
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'clear_merge' });
      if (result && result.merged === true) {
        dispatch({
          type: 'set_feedback',
          error: null,
          notice: `Merged #${staged.number} (${staged.method})`,
        });
      } else {
        dispatch({
          type: 'set_feedback',
          error: result?.message || `PR #${staged.number} was not merged by the remote host.`,
          notice: null,
        });
      }
    } catch (err) {
      if (!isCurrentContext(capturedKey)) return;
      dispatch({ type: 'clear_merge' });
      dispatch({ type: 'set_feedback', error: err instanceof Error ? err.message : String(err), notice: null });
    }
  };

  const livePRs = monitor?.pull_requests ?? [];

  return (
    <section className="space-y-2.5">
      {/* Header row: provider badge + refresh + new PR */}
      <div className="flex items-center justify-between gap-1">
        <div className="flex items-center gap-1.5 min-w-0">
          <GitPullRequest className="h-3.5 w-3.5 shrink-0 text-violet-400" />
          <span className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground truncate">
            {monitor?.remote
              ? `${monitor.remote.provider_name === 'gitlab' ? 'GitLab MR' : 'GitHub PR'} · ${monitor.remote.repo}`
              : 'Pull Requests'}
          </span>
        </div>
        <div className="flex items-center gap-0.5 shrink-0">
          {onRefresh && (
            <Button
              size="icon-sm"
              variant="ghost"
              onClick={onRefresh}
              disabled={loading}
              aria-label="Refresh pull requests"
              title="Refresh PR/CI status"
            >
              <RefreshCw className={cn('h-3 w-3', loading && 'animate-spin')} />
            </Button>
          )}
          {onCreateOrUpdatePR && monitor?.remote && !monitor.auth_required && (
            <Button
              size="icon-sm"
              variant="ghost"
              onClick={openCreateForm}
              aria-label="Create pull request"
              title="Create PR / Draft PR"
            >
              <Plus className="h-3.5 w-3.5" />
            </Button>
          )}
        </div>
      </div>

      {/* Active branch & bot target picker */}
      {(monitor?.active_branch || (onForwardToBotChat && enabledBots.length > 0)) && (
        <div className="flex items-center justify-between gap-1.5 rounded-md border border-border/60 bg-background/50 px-2 py-1 text-[10px]">
          {monitor?.active_branch ? (
            <span className="inline-flex items-center gap-1 min-w-0 font-mono text-muted-foreground">
              <GitBranch className="h-2.5 w-2.5 shrink-0 text-sky-400" />
              <span className="truncate">{monitor.active_branch}</span>
            </span>
          ) : (
            <span className="text-muted-foreground">Forward target</span>
          )}
          {onForwardToBotChat && enabledBots.length > 0 && (
            <div className="inline-flex items-center gap-1 shrink-0">
              <Bot className="h-2.5 w-2.5 text-violet-400" />
              <Select
                value={effectiveBotHandle}
                onValueChange={(val) => dispatch({ type: 'set_target_bot', handle: val })}
              >
                <SelectTrigger
                  size="xs"
                  aria-label="Target bot for PR actions"
                  className="h-5.5 w-auto min-w-[82px] px-1.5 font-mono text-[10px]"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {enabledBots.map((b) => (
                    <SelectItem key={b.id} value={b.handle}>
                      <span className="font-mono text-[11px]">{b.handle}</span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
        </div>
      )}

      {/* Auth required or warning banner */}
      {(monitor?.warning || error || state.actionError) && (
        <div className="rounded-md border border-amber-500/35 bg-amber-500/10 p-2 text-[10.5px] text-amber-200 space-y-1.5">
          <div className="flex items-start gap-1.5">
            {monitor?.auth_required ? (
              <KeyRound className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-300" />
            ) : (
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-300" />
            )}
            <span className="break-words">{state.actionError || error || monitor?.warning}</span>
          </div>
          {monitor?.auth_required && onOpenCredentialsSettings && (
            <Button
              size="sm"
              variant="secondary"
              className="h-6 px-2 text-[10px]"
              onClick={onOpenCredentialsSettings}
            >
              Configure Credentials
            </Button>
          )}
        </div>
      )}

      {state.actionNotice && (
        <div className="flex items-center gap-1.5 rounded-md border border-emerald-500/35 bg-emerald-500/10 px-2 py-1 text-[10.5px] text-emerald-300">
          <Check className="h-3 w-3 shrink-0" />
          <span>{state.actionNotice}</span>
        </div>
      )}

      {/* Create / Edit PR / Draft PR Form */}
      {state.form && (
        <form
          onSubmit={handleSubmitForm}
          className="rounded-md border border-primary/40 bg-card p-2.5 space-y-2 text-[11px]"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold text-foreground">
              {state.form.number ? `Edit PR #${state.form.number}` : 'New Pull Request'}
            </span>
            <div className="flex items-center gap-2">
              {onGeneratePRDraft && (
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  className="h-6 w-6 text-violet-300 hover:bg-violet-500/15 hover:text-violet-200"
                  disabled={state.formGenerating || state.formSubmitting}
                  onClick={() => void handleGenerateDraft()}
                  aria-label="Autofill PR title and description with Assistant"
                  title="Autofill title & description with Assistant"
                >
                  {state.formGenerating ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5" />
                  )}
                </Button>
              )}
              <label className="inline-flex items-center gap-1.5 text-[10.5px] text-muted-foreground cursor-pointer">
                <Switch
                  checked={state.form.draft}
                  onCheckedChange={(draft) => dispatch({ type: 'update_form', patch: { draft } })}
                  aria-label="Draft PR"
                />
                <span>Draft</span>
              </label>
            </div>
          </div>
          <Input
            value={state.form.title}
            onChange={(e) => dispatch({ type: 'update_form', patch: { title: e.target.value } })}
            placeholder="PR title..."
            required
            className="h-7 text-[11px]"
          />
          <Textarea
            rows={8}
            value={state.form.body}
            onChange={(e) => dispatch({ type: 'update_form', patch: { body: e.target.value } })}
            placeholder="Summary & verification notes..."
            className="min-h-[160px] max-h-[60vh] resize-y text-[11px] leading-relaxed"
          />
          <div className="grid grid-cols-2 gap-1.5">
            <Input
              value={state.form.headBranch}
              onChange={(e) => dispatch({ type: 'update_form', patch: { headBranch: e.target.value } })}
              placeholder="head branch"
              disabled={Boolean(state.form.number)}
              className="h-6.5 font-mono text-[10px]"
            />
            <Input
              value={state.form.baseBranch}
              onChange={(e) => dispatch({ type: 'update_form', patch: { baseBranch: e.target.value } })}
              placeholder="base branch"
              className="h-6.5 font-mono text-[10px]"
            />
          </div>
          <div className="flex justify-end gap-1.5">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6.5 text-[10.5px]"
              disabled={state.formSubmitting}
              onClick={() => dispatch({ type: 'close_form' })}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              size="sm"
              className="h-6.5 text-[10.5px]"
              disabled={state.formSubmitting || !state.form.title.trim()}
            >
              {state.formSubmitting && <Loader2 className="h-3 w-3 animate-spin" />}
              <span>
                {state.form.number ? 'Update PR' : state.form.draft ? 'Create Draft PR' : 'Create PR'}
              </span>
            </Button>
          </div>
        </form>
      )}

      {/* Live PR Cards */}
      {livePRs.length > 0 ? (
        <div className="space-y-2.5">
          {livePRs.map((detail) => {
            const { pr, ci, comments } = detail;
            const prKey = prIdentityKey(resolvedProjectId, detail.provider, pr.repo, pr.number);
            const isMerged = pr.state === 'merged';
            const isClosed = pr.state === 'closed';
            const isDraft = pr.draft || pr.state === 'draft';
            const checks = ci.checks ?? [];
            const mergeMethod: MergeMethod = state.mergeMethodByKey[prKey] ?? 'squash';
            const isStaged =
              state.stagedMerge !== null &&
              prIdentityKey(
                state.stagedMerge.targetProjectId,
                state.stagedMerge.provider,
                state.stagedMerge.repo,
                state.stagedMerge.number,
              ) === prKey;
            const isPreparingMerge = state.preparingMergeKey === prKey;
            const isMerging = state.mergingKey === prKey;

            return (
              <div
                key={prKey}
                className="rounded-lg border border-border/80 bg-card/85 p-2.5 space-y-2"
              >
                {/* PR Header Badges */}
                <div className="flex items-center justify-between gap-1">
                  <div className="flex items-center gap-1 flex-wrap">
                    <Badge
                      variant={
                        isMerged ? 'default' : isDraft ? 'secondary' : isClosed ? 'destructive' : 'info'
                      }
                      className="font-mono text-[9.5px]"
                    >
                      #{pr.number} · {isDraft ? 'draft' : pr.state}
                    </Badge>
                    <Badge
                      variant={
                        ci.overall === 'passing'
                          ? 'success'
                          : ci.overall === 'failing'
                            ? 'destructive'
                            : 'warning'
                      }
                      className="text-[9.5px]"
                    >
                      CI {ci.overall}
                      {ci.partial ? ' (partial)' : ''}
                    </Badge>
                    {detail.matches_branch === false && (
                      <Badge variant="secondary" className="text-[9px]">
                        other branch
                      </Badge>
                    )}
                  </div>
                  <div className="flex items-center gap-0.5 shrink-0">
                    {onCreateOrUpdatePR && !isMerged && !isClosed && (
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        onClick={() => openEditForm(detail)}
                        aria-label={`Edit PR #${pr.number}`}
                        title="Edit PR title / description / draft status"
                      >
                        <Pencil className="h-3 w-3" />
                      </Button>
                    )}
                    {pr.url && (
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-6 gap-1 px-1.5 text-[10px] text-sky-300 hover:bg-sky-500/15 hover:text-sky-200"
                        onClick={() => openExternalURL(pr.url!)}
                        aria-label={`Open PR #${pr.number} in browser`}
                        title={`Open ${pr.url}`}
                      >
                        <span>Open</span>
                        <ExternalLink className="h-3 w-3" />
                      </Button>
                    )}
                  </div>
                </div>

                {/* Title & Branch */}
                <div>
                  {pr.url ? (
                    <a
                      href={pr.url}
                      target="_blank"
                      rel="noopener noreferrer"
                      onClick={(e) => {
                        e.preventDefault();
                        openExternalURL(pr.url!);
                      }}
                      title={`Open PR #${pr.number} in browser`}
                      className="inline-flex items-start gap-1 text-xs font-semibold text-foreground leading-snug hover:text-sky-300 hover:underline cursor-pointer"
                    >
                      <span>{pr.title}</span>
                    </a>
                  ) : (
                    <div className="text-xs font-semibold text-foreground leading-snug">{pr.title}</div>
                  )}
                  <div className="mt-0.5 font-mono text-[10px] text-muted-foreground truncate">
                    {pr.head_branch} → {pr.base_branch}
                  </div>
                </div>

                {/* Merge Conflicts Warning */}
                {pr.has_conflicts && (
                  <div className="rounded-md border border-rose-500/40 bg-rose-500/10 p-2 space-y-1.5">
                    <div className="flex items-center gap-1.5 text-[10.5px] font-medium text-rose-300">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                      <span>Merge conflicts detected</span>
                    </div>
                    {onForwardToBotChat && (
                      <Button
                        size="sm"
                        variant="secondary"
                        className="h-6 px-2 text-[10px] w-full justify-center"
                        onClick={() => onForwardToBotChat(formatConflictForBot(effectiveBotHandle, detail))}
                      >
                        <Send className="h-2.5 w-2.5" />
                        <span>Send conflict to {effectiveBotHandle || 'chat'}</span>
                      </Button>
                    )}
                  </div>
                )}

                {/* Partial CI Warning */}
                {ci.warning && (
                  <div className="rounded border border-amber-500/35 bg-amber-500/10 px-2 py-1 text-[10px] text-amber-200">
                    {ci.warning}
                  </div>
                )}

                {/* CI Checks + Failed Log Excerpts */}
                {checks.length > 0 && (
                  <div className="space-y-1 border-t border-border/60 pt-2">
                    <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                      CI Pipeline ({checks.length})
                    </div>
                    <div className="space-y-1">
                      {checks.map((chk, idx) => {
                        const failed = chk.conclusion === 'failure' || chk.conclusion === 'error';
                        const passed = chk.conclusion === 'success';
                        const logKey = `${prKey}:${chk.name}:${idx}`;
                        const logOpen = Boolean(state.expandedLogs[logKey]);
                        return (
                          <div
                            key={logKey}
                            className="rounded border border-border/60 bg-background/50 px-2 py-1 space-y-1"
                          >
                            <div className="flex items-center justify-between gap-1 text-[10.5px]">
                              <span className="flex items-center gap-1.5 min-w-0">
                                {failed ? (
                                  <XCircle className="h-3 w-3 shrink-0 text-rose-400" />
                                ) : passed ? (
                                  <CheckCircle2 className="h-3 w-3 shrink-0 text-emerald-400" />
                                ) : (
                                  <Clock className="h-3 w-3 shrink-0 text-amber-400" />
                                )}
                                {chk.details_url ? (
                                  <a
                                    href={chk.details_url}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    onClick={(e) => {
                                      e.preventDefault();
                                      openExternalURL(chk.details_url!);
                                    }}
                                    title={`Open check: ${chk.name}`}
                                    className="truncate font-medium text-foreground/90 hover:text-sky-300 hover:underline cursor-pointer"
                                  >
                                    {chk.name}
                                  </a>
                                ) : (
                                  <span className="truncate font-medium text-foreground/90">{chk.name}</span>
                                )}
                              </span>
                              <div className="flex items-center gap-1 shrink-0">
                                {chk.log_excerpt && (
                                  <button
                                    type="button"
                                    onClick={() => dispatch({ type: 'toggle_log', key: logKey })}
                                    className="inline-flex items-center gap-0.5 rounded px-1 py-0.5 text-[9.5px] text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                                  >
                                    {logOpen ? (
                                      <ChevronDown className="h-2.5 w-2.5" />
                                    ) : (
                                      <ChevronRight className="h-2.5 w-2.5" />
                                    )}
                                    <Terminal className="h-2.5 w-2.5" />
                                    <span>Log</span>
                                  </button>
                                )}
                                {failed && onForwardToBotChat && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      onForwardToBotChat(formatCIFailureForBot(effectiveBotHandle, detail, chk))
                                    }
                                    className="inline-flex items-center gap-0.5 rounded bg-rose-500/15 px-1.5 py-0.5 text-[9.5px] font-medium text-rose-300 hover:bg-rose-500/25 cursor-pointer"
                                  >
                                    <Send className="h-2.5 w-2.5" />
                                    <span>Fix</span>
                                  </button>
                                )}
                              </div>
                            </div>
                            {logOpen && chk.log_excerpt && (
                              <pre className="max-h-36 overflow-auto rounded bg-black/40 p-1.5 font-mono text-[9.5px] text-rose-200/90 whitespace-pre-wrap break-all">
                                {chk.log_excerpt}
                              </pre>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}

                {/* Review Comments + Inline Reply + 1-click Send to Bot */}
                <div className="space-y-1.5 border-t border-border/60 pt-2">
                  <div className="flex items-center justify-between">
                    <span className="inline-flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                      <MessageSquare className="h-2.5 w-2.5" />
                      <span>Comments ({detail.comments_error ? '!' : comments.length})</span>
                    </span>
                    {onReplyComment && (
                      <button
                        type="button"
                        onClick={() =>
                          dispatch({
                            type: 'open_reply',
                            key: `general:${prKey}`,
                            targetProjectId: resolvedProjectId,
                          })
                        }
                        className="text-[10px] text-violet-300 hover:underline cursor-pointer"
                      >
                        + Comment
                      </button>
                    )}
                  </div>

                  {detail.comments_error ? (
                    <div className="rounded border border-amber-500/35 bg-amber-500/10 px-2 py-1.5 text-[10px] text-amber-200">
                      Failed to load review comments: {detail.comments_error}
                    </div>
                  ) : comments.length === 0 ? (
                    <div className="text-[10.5px] text-muted-foreground/75">No review comments yet</div>
                  ) : (
                    <div className="space-y-2">
                      {comments.map((cmt) => {
                        const replyId = cmt.discussion_id || cmt.id;
                        const key = `cmt:${prKey}:${cmt.id}`;
                        const isReplying = state.replyKey === key;
                        return (
                          <div
                            key={cmt.id}
                            className="rounded-md border border-border/70 bg-background/60 p-2.5 space-y-1.5 text-[11px]"
                          >
                            <div className="flex items-center justify-between gap-1.5">
                              <span className="font-semibold text-foreground/95 truncate">@{cmt.author}</span>
                              {cmt.created_at && (
                                <span className="shrink-0 text-[9.5px] text-muted-foreground">
                                  {formatRelativeTime(cmt.created_at)}
                                </span>
                              )}
                            </div>
                            {cmt.path && (
                              <div
                                title={`${cmt.path}${cmt.line ? `:${cmt.line}` : ''}`}
                                className="font-mono text-[9.5px] text-sky-300/90 break-all leading-snug"
                              >
                                {cmt.path}
                                {cmt.line ? `:${cmt.line}` : ''}
                              </div>
                            )}
                            <PRCommentBody body={cmt.body} />
                            <div className="flex items-center gap-2.5 pt-1 border-t border-border/40">
                              {onReplyComment && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    dispatch({
                                      type: 'open_reply',
                                      key,
                                      targetProjectId: resolvedProjectId,
                                    })
                                  }
                                  className="text-[10px] text-muted-foreground hover:text-foreground cursor-pointer"
                                >
                                  Reply
                                </button>
                              )}
                              {onForwardToBotChat && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    onForwardToBotChat(
                                      formatReviewCommentForBot(effectiveBotHandle, detail, cmt),
                                    )
                                  }
                                  className="inline-flex items-center gap-1 text-[10px] font-medium text-violet-300 hover:underline cursor-pointer"
                                >
                                  <Send className="h-2.5 w-2.5" />
                                  <span>Send to {effectiveBotHandle || 'bot'}</span>
                                </button>
                              )}
                            </div>

                            {isReplying && (
                              <div className="pt-1 space-y-1">
                                <Textarea
                                  rows={2}
                                  value={state.replyDraft}
                                  onChange={(e) => dispatch({ type: 'set_reply_draft', body: e.target.value })}
                                  placeholder={`Reply to @${cmt.author}...`}
                                  className="text-[10.5px]"
                                />
                                <div className="flex justify-end gap-1">
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    className="h-6 px-2 text-[10px]"
                                    onClick={() => dispatch({ type: 'close_reply' })}
                                  >
                                    Cancel
                                  </Button>
                                  <Button
                                    size="sm"
                                    className="h-6 px-2 text-[10px]"
                                    disabled={state.replySubmitting || !state.replyDraft.trim()}
                                    onClick={() => void handleSendReply(pr.number, replyId)}
                                  >
                                    {state.replySubmitting ? 'Posting…' : 'Post Reply'}
                                  </Button>
                                </div>
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}

                  {state.replyKey === `general:${prKey}` && (
                    <div className="space-y-1 pt-1">
                      <Textarea
                        rows={2}
                        value={state.replyDraft}
                        onChange={(e) => dispatch({ type: 'set_reply_draft', body: e.target.value })}
                        placeholder={`Add comment on #${pr.number}...`}
                        className="text-[10.5px]"
                      />
                      <div className="flex justify-end gap-1">
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[10px]"
                          onClick={() => dispatch({ type: 'close_reply' })}
                        >
                          Cancel
                        </Button>
                        <Button
                          size="sm"
                          className="h-6 px-2 text-[10px]"
                          disabled={state.replySubmitting || !state.replyDraft.trim()}
                          onClick={() => void handleSendReply(pr.number)}
                        >
                          {state.replySubmitting ? 'Posting…' : 'Post Comment'}
                        </Button>
                      </div>
                    </div>
                  )}
                </div>

                {/* Human-only Merge Control */}
                {onMergePRHuman && !isMerged && !isClosed && !isDraft && (
                  <div className="space-y-1.5 border-t border-border/70 pt-2">
                    <div className="flex items-center justify-between gap-2 text-[10px] text-muted-foreground">
                      <span className="inline-flex items-center gap-1 font-medium text-emerald-300/90">
                        <ShieldCheck className="h-3 w-3" />
                        <span>Human-only Merge</span>
                      </span>
                      <Select
                        value={mergeMethod}
                        onValueChange={(val) =>
                          dispatch({ type: 'set_merge_method', key: prKey, method: val as MergeMethod })
                        }
                      >
                        <SelectTrigger
                          size="xs"
                          aria-label={`Merge method for PR #${pr.number}`}
                          className="h-5.5 w-[108px] px-1.5 text-[10px]"
                        >
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="squash">Squash</SelectItem>
                          <SelectItem value="merge">Merge commit</SelectItem>
                          <SelectItem value="rebase">Rebase</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>

                    {isStaged && state.stagedMerge ? (
                      <div className="rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 space-y-1.5">
                        <p className="text-[10px] text-emerald-200">
                          Confirm explicit human merge of <strong>{state.stagedMerge.repo}#{state.stagedMerge.number}</strong> via{' '}
                          <code className="font-mono">{state.stagedMerge.method}</code>
                          {state.stagedMerge.headSha ? (
                            <>
                              {' '}at <code className="font-mono">{state.stagedMerge.headSha.slice(0, 7)}</code>
                            </>
                          ) : null}
                          ?
                        </p>
                        <div className="flex items-center justify-end gap-1.5">
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 px-2 text-[10px]"
                            disabled={isMerging}
                            onClick={() => dispatch({ type: 'clear_merge' })}
                          >
                            Cancel
                          </Button>
                          <Button
                            size="sm"
                            className="h-6 px-2.5 text-[10px] bg-emerald-600 hover:bg-emerald-500 text-white"
                            disabled={isMerging}
                            onClick={() => void handleConfirmHumanMerge(prKey)}
                          >
                            {isMerging ? (
                              <Loader2 className="h-3 w-3 animate-spin" />
                            ) : (
                              <GitMerge className="h-3 w-3" />
                            )}
                            <span>Confirm Merge</span>
                          </Button>
                        </div>
                      </div>
                    ) : (
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={pr.has_conflicts || isPreparingMerge || isMerging}
                        onClick={() => void handleStartHumanMerge(detail, prKey)}
                        className="w-full h-7 text-[11px] justify-center border border-emerald-500/30 hover:bg-emerald-500/15 hover:text-emerald-200 disabled:opacity-50"
                      >
                        {isPreparingMerge ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <GitMerge className="h-3.5 w-3.5" />
                        )}
                        <span>
                          {pr.has_conflicts
                            ? 'Resolve conflicts before merging'
                            : isPreparingMerge
                              ? 'Preparing human merge…'
                              : `Merge PR #${pr.number}`}
                        </span>
                      </Button>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      ) : cachedPullRequests.length > 0 ? (
        <div className="space-y-1.5">
          {cachedPullRequests.map((pr) => (
            <div key={pr.ID} className="rounded-md border border-border/70 bg-card/80 p-2.5 space-y-1.5">
              <div className="flex items-center justify-between gap-1">
                <Badge variant="info" className="font-mono">
                  #{pr.ExternalID} · {pr.State}
                </Badge>
                <Badge
                  variant={
                    pr.CIStatus === 'passing'
                      ? 'success'
                      : pr.CIStatus === 'failing'
                        ? 'destructive'
                        : 'warning'
                  }
                >
                  CI {pr.CIStatus}
                </Badge>
              </div>
              <div className="text-xs font-medium text-foreground leading-snug">{pr.Title}</div>
              <div className="flex items-center justify-between text-[10px] font-mono text-muted-foreground">
                <span className="truncate">
                  {pr.HeadBranch} → {pr.BaseBranch}
                </span>
                {pr.URL && (
                  <button
                    type="button"
                    onClick={() => openExternalURL(pr.URL)}
                    className="text-violet-300 hover:underline inline-flex items-center gap-0.5 shrink-0 ml-1 cursor-pointer"
                  >
                    Open <ExternalLink className="h-2.5 w-2.5" />
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      ) : (
        <div className="rounded-md border border-dashed border-border/70 p-3 text-center space-y-2">
          <div className="text-[11px] text-muted-foreground">
            {loading ? 'Loading PR/MR status…' : 'No linked PRs for this branch yet'}
          </div>
          {onCreateOrUpdatePR && monitor?.remote && !monitor.auth_required && !state.form && (
            <Button size="sm" variant="secondary" className="h-6.5 text-[10.5px]" onClick={openCreateForm}>
              <Plus className="h-3 w-3" />
              <span>Create PR / Draft PR</span>
            </Button>
          )}
        </div>
      )}
    </section>
  );
}
