import { useState } from 'react';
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
  Terminal,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input, Textarea } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { openExternalURL } from '@/shared/lib/openExternal';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import type {
  CICheckDTO,
  CreateOrUpdatePRPayload,
  EffectiveBotProfile,
  HumanMergePRPayload,
  MergePRResultDTO,
  PRMonitorViewDTO,
  PullRequestDetailDTO,
  PullRequestDTO,
  ReplyPRCommentPayload,
  ReviewCommentDTO,
} from '@/shared/api/types';

export interface PRMonitorPanelProps {
  monitor: PRMonitorViewDTO | null;
  cachedPullRequests: PullRequestDTO[];
  loading?: boolean;
  error?: string | null;
  bots?: EffectiveBotProfile[];
  onRefresh?: () => void;
  onCreateOrUpdatePR?: (payload: CreateOrUpdatePRPayload) => Promise<unknown>;
  onReplyComment?: (number: number, payload: ReplyPRCommentPayload) => Promise<unknown>;
  onMergePRHuman?: (number: number, payload: HumanMergePRPayload) => Promise<MergePRResultDTO | unknown>;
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
  monitor,
  cachedPullRequests,
  loading = false,
  error = null,
  bots = [],
  onRefresh,
  onCreateOrUpdatePR,
  onReplyComment,
  onMergePRHuman,
  onForwardToBotChat,
  onOpenCredentialsSettings,
}: PRMonitorPanelProps) {
  const enabledBots = bots.filter((b) => b.enabled);
  const defaultBotHandle = enabledBots.find((b) => b.role === 'coder')?.handle ?? enabledBots[0]?.handle ?? '';

  const [targetBotHandle, setTargetBotHandle] = useState(defaultBotHandle);
  const [formMode, setFormMode] = useState<null | { number?: number }>(null);
  const [prTitle, setPrTitle] = useState('');
  const [prBody, setPrBody] = useState('');
  const [prHead, setPrHead] = useState('');
  const [prBase, setPrBase] = useState('');
  const [prDraft, setPrDraft] = useState(false);
  const [formSubmitting, setFormSubmitting] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [actionNotice, setActionNotice] = useState<string | null>(null);

  const [expandedLogs, setExpandedLogs] = useState<Record<string, boolean>>({});
  const [replyingKey, setReplyingKey] = useState<string | null>(null);
  const [replyDraft, setReplyDraft] = useState('');
  const [replySubmitting, setReplySubmitting] = useState(false);

  const [mergeMethodByPR, setMergeMethodByPR] = useState<Record<number, 'squash' | 'merge' | 'rebase'>>({});
  const [confirmMergePR, setConfirmMergePR] = useState<number | null>(null);
  const [mergingPR, setMergingPR] = useState<number | null>(null);

  const effectiveBotHandle = targetBotHandle || defaultBotHandle;

  const openCreateForm = () => {
    setActionError(null);
    setActionNotice(null);
    setPrTitle('');
    setPrBody('');
    setPrHead(monitor?.active_branch ?? '');
    setPrBase(monitor?.base_branch ?? 'main');
    setPrDraft(false);
    setFormMode({});
  };

  const openEditForm = (detail: PullRequestDetailDTO) => {
    setActionError(null);
    setActionNotice(null);
    setPrTitle(detail.pr.title);
    setPrBody(detail.pr.body ?? '');
    setPrHead(detail.pr.head_branch);
    setPrBase(detail.pr.base_branch);
    setPrDraft(detail.pr.draft);
    setFormMode({ number: detail.pr.number });
  };

  const handleSubmitForm = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!onCreateOrUpdatePR || !prTitle.trim()) return;
    setFormSubmitting(true);
    setActionError(null);
    setActionNotice(null);
    try {
      await onCreateOrUpdatePR({
        thread_id: monitor?.thread_id,
        worktree_id: monitor?.worktree_id,
        number: formMode?.number,
        title: prTitle.trim(),
        body: prBody,
        head_branch: prHead.trim() || undefined,
        base_branch: prBase.trim() || undefined,
        draft: prDraft,
      });
      setActionNotice(formMode?.number ? `Updated PR #${formMode.number}` : 'Pull request created');
      setFormMode(null);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      setFormSubmitting(false);
    }
  };

  const handleSendReply = async (prNumber: number, commentId?: string) => {
    if (!onReplyComment || !replyDraft.trim()) return;
    setReplySubmitting(true);
    setActionError(null);
    try {
      await onReplyComment(prNumber, {
        thread_id: monitor?.thread_id,
        comment_id: commentId,
        body: replyDraft.trim(),
      });
      setReplyDraft('');
      setReplyingKey(null);
      setActionNotice(`Posted comment on #${prNumber}`);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      setReplySubmitting(false);
    }
  };

  const handleConfirmHumanMerge = async (prNumber: number) => {
    if (!onMergePRHuman) return;
    setMergingPR(prNumber);
    setActionError(null);
    setActionNotice(null);
    try {
      const method = mergeMethodByPR[prNumber] ?? 'squash';
      await onMergePRHuman(prNumber, {
        thread_id: monitor?.thread_id,
        worktree_id: monitor?.worktree_id,
        method,
        confirm_human: true,
      });
      setConfirmMergePR(null);
      setActionNotice(`Merged #${prNumber} (${method})`);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      setMergingPR(null);
    }
  };

  const livePRs = monitor?.pull_requests ?? [];

  return (
    <section className="space-y-2.5">
      {/* Header row: provider badge + branch + refresh + new PR */}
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
            <label className="inline-flex items-center gap-1 shrink-0 text-muted-foreground">
              <Bot className="h-2.5 w-2.5 text-violet-400" />
              <select
                aria-label="Target bot for PR actions"
                value={effectiveBotHandle}
                onChange={(e) => setTargetBotHandle(e.target.value)}
                className="rounded border border-border/70 bg-panel px-1 py-0.5 font-mono text-[10px] text-foreground outline-none"
              >
                {enabledBots.map((b) => (
                  <option key={b.id} value={b.handle}>
                    {b.handle}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
      )}

      {/* Auth required or warning banner */}
      {(monitor?.warning || error || actionError) && (
        <div className="rounded-md border border-amber-500/35 bg-amber-500/10 p-2 text-[10.5px] text-amber-200 space-y-1.5">
          <div className="flex items-start gap-1.5">
            {monitor?.auth_required ? (
              <KeyRound className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-300" />
            ) : (
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5 text-amber-300" />
            )}
            <span className="break-words">{actionError || error || monitor?.warning}</span>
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

      {actionNotice && (
        <div className="flex items-center gap-1.5 rounded-md border border-emerald-500/35 bg-emerald-500/10 px-2 py-1 text-[10.5px] text-emerald-300">
          <Check className="h-3 w-3 shrink-0" />
          <span>{actionNotice}</span>
        </div>
      )}

      {/* Create / Edit PR / Draft PR Form */}
      {formMode && (
        <form
          onSubmit={handleSubmitForm}
          className="rounded-md border border-primary/40 bg-card p-2.5 space-y-2 text-[11px]"
        >
          <div className="flex items-center justify-between">
            <span className="font-semibold text-foreground">
              {formMode.number ? `Edit PR #${formMode.number}` : 'New Pull Request'}
            </span>
            <label className="inline-flex items-center gap-1.5 text-[10.5px] text-muted-foreground cursor-pointer">
              <Switch checked={prDraft} onCheckedChange={setPrDraft} aria-label="Draft PR" />
              <span>Draft</span>
            </label>
          </div>
          <Input
            value={prTitle}
            onChange={(e) => setPrTitle(e.target.value)}
            placeholder="PR title..."
            required
            className="h-7 text-[11px]"
          />
          <Textarea
            rows={3}
            value={prBody}
            onChange={(e) => setPrBody(e.target.value)}
            placeholder="Summary & verification notes..."
            className="text-[11px]"
          />
          <div className="grid grid-cols-2 gap-1.5">
            <Input
              value={prHead}
              onChange={(e) => setPrHead(e.target.value)}
              placeholder="head branch"
              disabled={Boolean(formMode.number)}
              className="h-6.5 font-mono text-[10px]"
            />
            <Input
              value={prBase}
              onChange={(e) => setPrBase(e.target.value)}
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
              disabled={formSubmitting}
              onClick={() => setFormMode(null)}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              size="sm"
              className="h-6.5 text-[10.5px]"
              disabled={formSubmitting || !prTitle.trim()}
            >
              {formSubmitting && <Loader2 className="h-3 w-3 animate-spin" />}
              <span>{formMode.number ? 'Update PR' : prDraft ? 'Create Draft PR' : 'Create PR'}</span>
            </Button>
          </div>
        </form>
      )}

      {/* Live PR Cards */}
      {livePRs.length > 0 ? (
        <div className="space-y-2.5">
          {livePRs.map((detail) => {
            const { pr, ci, comments } = detail;
            const isMerged = pr.state === 'merged';
            const isClosed = pr.state === 'closed';
            const isDraft = pr.draft || pr.state === 'draft';
            const checks = ci.checks ?? [];
            const mergeMethod = mergeMethodByPR[pr.number] ?? 'squash';

            return (
              <div
                key={`${detail.provider}-${pr.number}`}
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
                    </Badge>
                  </div>
                  <div className="flex items-center gap-0.5 shrink-0">
                    {onCreateOrUpdatePR && !isMerged && !isClosed && (
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        onClick={() => openEditForm(detail)}
                        aria-label={`Edit PR #${pr.number}`}
                        title="Edit PR title / draft status"
                      >
                        <Pencil className="h-3 w-3" />
                      </Button>
                    )}
                    {pr.url && (
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        onClick={() => openExternalURL(pr.url!)}
                        aria-label={`Open PR #${pr.number} in browser`}
                        title="Open in browser"
                      >
                        <ExternalLink className="h-3 w-3" />
                      </Button>
                    )}
                  </div>
                </div>

                {/* Title & Branch */}
                <div>
                  <div className="text-xs font-semibold text-foreground leading-snug">{pr.title}</div>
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
                        const logKey = `${pr.number}:${chk.name}:${idx}`;
                        const logOpen = Boolean(expandedLogs[logKey]);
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
                                <span className="truncate font-medium text-foreground/90">{chk.name}</span>
                              </span>
                              <div className="flex items-center gap-1 shrink-0">
                                {chk.log_excerpt && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      setExpandedLogs((prev) => ({ ...prev, [logKey]: !prev[logKey] }))
                                    }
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
                      <span>Comments ({comments.length})</span>
                    </span>
                    {onReplyComment && (
                      <button
                        type="button"
                        onClick={() => {
                          setReplyingKey(`general:${pr.number}`);
                          setReplyDraft('');
                        }}
                        className="text-[10px] text-violet-300 hover:underline cursor-pointer"
                      >
                        + Comment
                      </button>
                    )}
                  </div>

                  {comments.length === 0 ? (
                    <div className="text-[10.5px] text-muted-foreground/75">No review comments yet</div>
                  ) : (
                    <div className="space-y-1.5 max-h-56 overflow-y-auto pr-0.5">
                      {comments.map((cmt) => {
                        const replyId = cmt.discussion_id || cmt.id;
                        const key = `cmt:${pr.number}:${cmt.id}`;
                        const isReplying = replyingKey === key;
                        return (
                          <div
                            key={cmt.id}
                            className="rounded border border-border/60 bg-background/55 p-2 space-y-1 text-[10.5px]"
                          >
                            <div className="flex items-center justify-between gap-1">
                              <span className="font-semibold text-foreground/95">@{cmt.author}</span>
                              {cmt.created_at && (
                                <span className="text-[9.5px] text-muted-foreground">
                                  {formatRelativeTime(cmt.created_at)}
                                </span>
                              )}
                            </div>
                            {cmt.path && (
                              <div className="font-mono text-[9.5px] text-sky-300/90 truncate">
                                {cmt.path}
                                {cmt.line ? `:${cmt.line}` : ''}
                              </div>
                            )}
                            <p className="text-foreground/85 whitespace-pre-wrap break-words leading-snug">
                              {cmt.body}
                            </p>
                            <div className="flex items-center gap-2 pt-0.5">
                              {onReplyComment && (
                                <button
                                  type="button"
                                  onClick={() => {
                                    setReplyingKey(isReplying ? null : key);
                                    setReplyDraft('');
                                  }}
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
                                  value={replyDraft}
                                  onChange={(e) => setReplyDraft(e.target.value)}
                                  placeholder={`Reply to @${cmt.author}...`}
                                  className="text-[10.5px]"
                                />
                                <div className="flex justify-end gap-1">
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    className="h-6 px-2 text-[10px]"
                                    onClick={() => setReplyingKey(null)}
                                  >
                                    Cancel
                                  </Button>
                                  <Button
                                    size="sm"
                                    className="h-6 px-2 text-[10px]"
                                    disabled={replySubmitting || !replyDraft.trim()}
                                    onClick={() => void handleSendReply(pr.number, replyId)}
                                  >
                                    {replySubmitting ? 'Posting…' : 'Post Reply'}
                                  </Button>
                                </div>
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}

                  {replyingKey === `general:${pr.number}` && (
                    <div className="space-y-1 pt-1">
                      <Textarea
                        rows={2}
                        value={replyDraft}
                        onChange={(e) => setReplyDraft(e.target.value)}
                        placeholder={`Add comment on #${pr.number}...`}
                        className="text-[10.5px]"
                      />
                      <div className="flex justify-end gap-1">
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[10px]"
                          onClick={() => setReplyingKey(null)}
                        >
                          Cancel
                        </Button>
                        <Button
                          size="sm"
                          className="h-6 px-2 text-[10px]"
                          disabled={replySubmitting || !replyDraft.trim()}
                          onClick={() => void handleSendReply(pr.number)}
                        >
                          {replySubmitting ? 'Posting…' : 'Post Comment'}
                        </Button>
                      </div>
                    </div>
                  )}
                </div>

                {/* Human-only Merge Control */}
                {onMergePRHuman && !isMerged && !isClosed && !isDraft && (
                  <div className="space-y-1.5 border-t border-border/70 pt-2">
                    <div className="flex items-center justify-between text-[10px] text-muted-foreground">
                      <span className="inline-flex items-center gap-1 font-medium text-emerald-300/90">
                        <ShieldCheck className="h-3 w-3" />
                        <span>Human-only Merge</span>
                      </span>
                      <select
                        aria-label={`Merge method for PR #${pr.number}`}
                        value={mergeMethod}
                        onChange={(e) =>
                          setMergeMethodByPR((prev) => ({
                            ...prev,
                            [pr.number]: e.target.value as 'squash' | 'merge' | 'rebase',
                          }))
                        }
                        className="rounded border border-border/70 bg-background px-1.5 py-0.5 text-[10px] text-foreground outline-none"
                      >
                        <option value="squash">Squash</option>
                        <option value="merge">Merge commit</option>
                        <option value="rebase">Rebase</option>
                      </select>
                    </div>

                    {confirmMergePR === pr.number ? (
                      <div className="rounded-md border border-emerald-500/40 bg-emerald-500/10 p-2 space-y-1.5">
                        <p className="text-[10px] text-emerald-200">
                          Confirm explicit human merge of <strong>#{pr.number}</strong> via{' '}
                          <code className="font-mono">{mergeMethod}</code>?
                        </p>
                        <div className="flex items-center justify-end gap-1.5">
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 px-2 text-[10px]"
                            disabled={mergingPR === pr.number}
                            onClick={() => setConfirmMergePR(null)}
                          >
                            Cancel
                          </Button>
                          <Button
                            size="sm"
                            className="h-6 px-2.5 text-[10px] bg-emerald-600 hover:bg-emerald-500 text-white"
                            disabled={mergingPR === pr.number}
                            onClick={() => void handleConfirmHumanMerge(pr.number)}
                          >
                            {mergingPR === pr.number ? (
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
                        disabled={pr.has_conflicts || mergingPR === pr.number}
                        onClick={() => setConfirmMergePR(pr.number)}
                        className="w-full h-7 text-[11px] justify-center border border-emerald-500/30 hover:bg-emerald-500/15 hover:text-emerald-200 disabled:opacity-50"
                      >
                        <GitMerge className="h-3.5 w-3.5" />
                        <span>{pr.has_conflicts ? 'Resolve conflicts before merging' : `Merge PR #${pr.number}`}</span>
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
          {onCreateOrUpdatePR && monitor?.remote && !monitor.auth_required && !formMode && (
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
