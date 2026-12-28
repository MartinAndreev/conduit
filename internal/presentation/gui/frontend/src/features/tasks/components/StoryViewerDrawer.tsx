import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import {
  ArrowRight,
  CheckCircle2,
  Circle,
  Clock,
  ExternalLink,
  FileText,
  Gauge,
  ListChecks,
  MessageSquare,
  Pencil,
  RefreshCw,
  Send,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogCloseButton, DialogTitle, SidePanelContent } from '@/shared/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Callout } from '@/shared/ui/callout';
import { Card } from '@/shared/ui/card';
import { EmptyState } from '@/shared/ui/empty-state';
import { LoadingState, Spinner } from '@/shared/ui/spinner';
import { cn } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import { usePMStoryDetail } from '../api/queries';
import { usePMMutations } from '../api/commands';
import type {
  KanbanBoardCardDTO,
  KanbanStatus,
  PMStoryDetailDTO,
  SpecTaskItemDTO,
} from '../api/types';
import { useStoryViewerState } from '../hooks/useStoryViewerState';

export interface StoryViewerDrawerProps {
  open: boolean;
  card: KanbanBoardCardDTO | null;
  transport?: DaemonTransport | null;
  /** Optional static detail fixture used in Storybook & unit tests when transport is absent. */
  staticDetail?: PMStoryDetailDTO | null;
  openingThread?: boolean;
  onClose: () => void;
  onOpenThread?: (card: KanbanBoardCardDTO) => void | Promise<void>;
  onEditLocalCard?: (card: KanbanBoardCardDTO) => void;
  onTransitionLocalCard?: (card: KanbanBoardCardDTO, status: KanbanStatus) => void;
  onSubmitCommentOverride?: (body: string) => void | Promise<void>;
  onTransitionOverride?: (status: KanbanStatus) => void | Promise<void>;
  onToggleSpecTaskOverride?: (taskIndex: number, done: boolean) => void | Promise<void>;
}

const PROVIDER_LABELS: Record<string, string> = {
  linear: 'Linear',
  speckit: 'GitHub Spec Kit',
  jira: 'Jira',
  clickup: 'ClickUp',
  github: 'GitHub',
  local: 'Local Kanban',
};

function resolveStoryTarget(card: KanbanBoardCardDTO | null) {
  if (!card) return null;
  const provider = (card.external_provider || card.source || 'local').toLowerCase();
  const storyId = card.external_id || card.key || card.id;
  return {
    provider,
    storyId,
    projectId: card.project_id,
    isExternalPM: provider === 'linear' || provider === 'speckit' || provider === 'jira' || provider === 'clickup',
  };
}

function formatTimestamp(raw?: string): string {
  if (!raw) return '';
  const dt = new Date(raw);
  if (Number.isNaN(dt.getTime())) return raw;
  return dt.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function StoryViewerDrawer({
  open,
  card,
  transport = null,
  staticDetail = null,
  openingThread = false,
  onClose,
  onOpenThread,
  onEditLocalCard,
  onTransitionLocalCard,
  onSubmitCommentOverride,
  onTransitionOverride,
  onToggleSpecTaskOverride,
}: StoryViewerDrawerProps) {
  const target = resolveStoryTarget(card);
  const storyIdentity = card
    ? `${card.project_id}:${target?.provider ?? 'local'}:${target?.storyId ?? card.id}`
    : 'none';

  const { state, dispatch, isCurrentIdentity } = useStoryViewerState(storyIdentity);

  const detailQuery = usePMStoryDetail(
    open && target?.isExternalPM ? transport : null,
    open && target?.isExternalPM
      ? {
          provider: target.provider,
          storyId: target.storyId,
          projectId: target.projectId,
        }
      : null,
  );
  const pmMutations = usePMMutations(transport);

  if (!open || !card || !target) return null;

  const detail: PMStoryDetailDTO | null = detailQuery.data ?? staticDetail;
  const displayKey = detail?.story.key || card.key;
  const displayTitle = detail?.story.title || card.title;
  const displayDescription = detail?.story.description ?? card.description ?? '';
  const displayStatus = (detail?.story.status_kind as KanbanStatus | undefined) || card.status;
  const displayStatusLabel = detail?.story.status || card.status_label || card.status;
  const displayAssignee = detail?.story.assignee || card.assignee;
  const displayLabels = detail?.story.labels?.length ? detail.story.labels : (card.labels ?? []);
  const displayURL = detail?.story.url || card.external_url;
  const comments = detail?.comments ?? [];
  const commentsError = detail?.comments_error;
  const specTasks = detail?.spec_tasks;
  const rateLimit = detail?.rate_limit;
  const canComment = target.isExternalPM && (Boolean(transport) || Boolean(onSubmitCommentOverride));

  const handleStatusChange = async (nextStatus: KanbanStatus) => {
    if (!target.isExternalPM) {
      onTransitionLocalCard?.(card, nextStatus);
      return;
    }
    const capturedIdentity = storyIdentity;
    dispatch({ type: 'set_transitioning_status', active: true });
    dispatch({ type: 'set_banner', banner: null });
    try {
      if (onTransitionOverride) {
        await onTransitionOverride(nextStatus);
      } else {
        await pmMutations.transitionStory.mutateAsync({
          projectId: target.projectId,
          provider: target.provider,
          storyId: target.storyId,
          status: nextStatus,
        });
      }
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({
          type: 'set_banner',
          banner: { kind: 'success', text: `Moved ${displayKey} to ${nextStatus.replace('_', ' ')}` },
        });
      }
    } catch (err) {
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({
          type: 'set_banner',
          banner: { kind: 'error', text: err instanceof Error ? err.message : String(err) },
        });
      }
    } finally {
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({ type: 'set_transitioning_status', active: false });
      }
    }
  };

  const handleSubmitComment = async (e?: React.FormEvent) => {
    e?.preventDefault();
    const trimmed = state.commentDraft.trim();
    if (!trimmed || !canComment) return;
    const capturedIdentity = storyIdentity;
    dispatch({ type: 'set_submitting_comment', active: true });
    dispatch({ type: 'set_banner', banner: null });
    try {
      if (onSubmitCommentOverride) {
        await onSubmitCommentOverride(trimmed);
      } else {
        await pmMutations.addComment.mutateAsync({
          projectId: target.projectId,
          provider: target.provider,
          storyId: target.storyId,
          body: trimmed,
        });
      }
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({ type: 'comment_succeeded', message: 'Comment posted' });
      }
    } catch (err) {
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({ type: 'set_submitting_comment', active: false });
        dispatch({
          type: 'set_banner',
          banner: { kind: 'error', text: err instanceof Error ? err.message : String(err) },
        });
      }
    }
  };

  const handleToggleSpecTask = async (item: SpecTaskItemDTO) => {
    if (target.provider !== 'speckit') return;
    const capturedIdentity = storyIdentity;
    const nextDone = item.status !== 'done';
    dispatch({ type: 'set_toggling_task', index: item.index });
    dispatch({ type: 'set_banner', banner: null });
    try {
      if (onToggleSpecTaskOverride) {
        await onToggleSpecTaskOverride(item.index, nextDone);
      } else {
        await pmMutations.toggleSpecTask.mutateAsync({
          projectId: target.projectId,
          storyId: target.storyId,
          taskIndex: item.index,
          done: nextDone,
        });
      }
    } catch (err) {
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({
          type: 'set_banner',
          banner: { kind: 'error', text: err instanceof Error ? err.message : String(err) },
        });
      }
    } finally {
      if (isCurrentIdentity(capturedIdentity)) {
        dispatch({ type: 'set_toggling_task', index: null });
      }
    }
  };

  return (
    <Dialog open modal={false} onOpenChange={(next) => !next && onClose()}>
      <SidePanelContent
        dismissible={!state.submittingComment && !state.transitioningStatus}
        aria-describedby={undefined}
        data-testid="story-viewer-drawer"
        className="max-w-xl"
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-3 border-b border-border px-4 py-3">
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="font-mono text-xs font-semibold text-primary">{displayKey}</span>
              <Badge variant="outline" className="text-[10px]">
                {PROVIDER_LABELS[target.provider] ?? target.provider}
              </Badge>
              <Badge variant="secondary" className="text-[10px]">
                {card.project_name}
              </Badge>
              {rateLimit && (rateLimit.daily_limit || rateLimit.cooldown_until) && (
                <Badge
                  variant={rateLimit.cooldown_until ? 'destructive' : 'outline'}
                  className="inline-flex items-center gap-1 text-[10px] font-mono"
                  title={
                    rateLimit.cooldown_until
                      ? `Rate-limited until ${formatTimestamp(rateLimit.cooldown_until)}`
                      : `Daily safety budget: ${rateLimit.daily_used ?? 0}/${rateLimit.daily_limit}`
                  }
                >
                  <Gauge className="h-3 w-3" />
                  {rateLimit.cooldown_until
                    ? 'Rate-limited'
                    : `${rateLimit.daily_used ?? 0}/${rateLimit.daily_limit} daily`}
                </Badge>
              )}
            </div>
            <DialogTitle className="leading-snug break-words">{displayTitle}</DialogTitle>
          </div>

          <div className="flex items-center gap-1 shrink-0">
            {target.isExternalPM && transport && (
              <Button
                size="icon-sm"
                variant="ghost"
                onClick={() => void detailQuery.refetch()}
                aria-label="Refresh story"
                title="Refresh story & comments"
              >
                <RefreshCw className={cn('h-3.5 w-3.5', detailQuery.isFetching && 'animate-spin')} />
              </Button>
            )}
            {displayURL && (
              <a
                href={displayURL}
                target="_blank"
                rel="noreferrer"
                className="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
                aria-label={`Open ${displayKey} in ${PROVIDER_LABELS[target.provider] ?? target.provider}`}
              >
                <ExternalLink className="h-3.5 w-3.5" />
              </a>
            )}
            <DialogCloseButton label="Close story viewer" />
          </div>
        </div>

        {/* Metadata + Actions Bar */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-background/40 px-4 py-2 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex items-center gap-1.5">
              <span className="text-[11px] text-muted-foreground">Status</span>
              <Select
                value={displayStatus}
                disabled={state.transitioningStatus}
                onValueChange={(v) => void handleStatusChange(v as KanbanStatus)}
              >
                <SelectTrigger size="sm" aria-label="Story status" className="h-7 w-[132px] text-[11.5px]">
                  <SelectValue placeholder={displayStatusLabel} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="backlog">Backlog</SelectItem>
                  <SelectItem value="in_progress">In Progress</SelectItem>
                  <SelectItem value="in_review">In Review</SelectItem>
                  <SelectItem value="done">Done</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {displayAssignee && (
              <Badge variant="secondary" className="text-[10.5px]">
                {displayAssignee}
              </Badge>
            )}
            {displayLabels.map((lbl) => (
              <Badge key={lbl} variant="outline" className="text-[10px]">
                {lbl}
              </Badge>
            ))}
          </div>

          <div className="flex items-center gap-1.5">
            {!target.isExternalPM && !card.read_only && onEditLocalCard && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => onEditLocalCard(card)}
                className="h-7 text-[11px]"
              >
                <Pencil className="h-3 w-3" />
                <span>Edit</span>
              </Button>
            )}
            {onOpenThread && (
              <Button
                size="sm"
                variant={card.linked_thread ? 'secondary' : 'default'}
                disabled={openingThread}
                onClick={() => void onOpenThread(card)}
                className="h-7 text-[11px]"
              >
                {openingThread ? (
                  <Spinner size="sm" />
                ) : (
                  <ArrowRight className="h-3 w-3" />
                )}
                <span>{card.linked_thread ? 'Open Thread' : 'Start Thread'}</span>
              </Button>
            )}
          </div>
        </div>

        {/* Feedback Banner */}
        {(state.banner || detailQuery.error) && (
          <Callout
            variant="banner"
            tone={state.banner?.kind === 'success' && !detailQuery.error ? 'success' : 'danger'}
            onDismiss={state.banner ? () => dispatch({ type: 'set_banner', banner: null }) : undefined}
            className="px-4"
          >
            {state.banner?.text ||
              (detailQuery.error instanceof Error ? detailQuery.error.message : 'Failed to load story details')}
          </Callout>
        )}

        {/* Scrollable Body */}
        <div className="flex-1 overflow-y-auto px-4 py-3 space-y-4">
          {detailQuery.isLoading && !detail && (
            <LoadingState className="justify-start py-6">
              Loading story from {PROVIDER_LABELS[target.provider] ?? target.provider}...
            </LoadingState>
          )}

          {/* GitHub Spec Kit tasks.md Progress Panel */}
          {specTasks && specTasks.total > 0 && (
            <Card data-testid="speckit-tasks-progress" variant="inset" padding="md" className="space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
                  <ListChecks className="h-3.5 w-3.5 text-emerald-400" />
                  <span>Spec Kit Tasks (`tasks.md`)</span>
                </div>
                <span className="font-mono text-[11px] text-emerald-400">
                  {specTasks.done}/{specTasks.total} ({specTasks.percent}%)
                </span>
              </div>

              <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                <div
                  className="h-full rounded-full bg-emerald-500 transition-all"
                  style={{ width: `${specTasks.percent}%` }}
                />
              </div>

              {specTasks.items && specTasks.items.length > 0 && (
                <ul className="space-y-1.5 pt-1">
                  {specTasks.items.map((item) => {
                    const busy = state.togglingTaskIndex === item.index;
                    return (
                      <li key={`${item.index}-${item.line}`}>
                        <button
                          type="button"
                          disabled={busy || (!transport && !onToggleSpecTaskOverride)}
                          onClick={() => void handleToggleSpecTask(item)}
                          className="flex w-full items-start gap-2 rounded-md px-1.5 py-1 text-left text-xs hover:bg-accent/50 transition-colors cursor-pointer disabled:cursor-default"
                        >
                          {busy ? (
                            <Spinner className="mt-0.5 text-primary" />
                          ) : item.status === 'done' ? (
                            <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                          ) : item.status === 'in_progress' ? (
                            <Clock className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400" />
                          ) : (
                            <Circle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                          )}
                          <span
                            className={cn(
                              'leading-snug',
                              item.status === 'done' && 'line-through text-muted-foreground',
                            )}
                          >
                            {item.text}
                          </span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </Card>
          )}

          {/* Story Description (Markdown) */}
          <section className="space-y-2">
            <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
              <FileText className="h-3.5 w-3.5" />
              <span>Description</span>
            </div>
            {displayDescription.trim() ? (
              <div className="prose prose-invert prose-xs max-w-none rounded-lg border border-border/70 bg-background/40 p-3 text-xs leading-relaxed text-foreground/90 [&_a]:text-primary [&_a]:underline [&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_code]:py-0.5 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:bg-muted/70 [&_pre]:p-2.5 [&_ul]:list-disc [&_ul]:pl-4 [&_ol]:list-decimal [&_ol]:pl-4">
                <ReactMarkdown
                  remarkPlugins={[remarkGfm]}
                  components={{
                    a: ({ node: _node, ...props }) => (
                      <a {...props} target="_blank" rel="noreferrer" />
                    ),
                  }}
                >
                  {displayDescription}
                </ReactMarkdown>
              </div>
            ) : (
              <EmptyState bordered>
                No description provided.
              </EmptyState>
            )}
          </section>

          {/* Inline Comments Thread */}
          {target.isExternalPM && (
            <section className="space-y-2.5">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                  <MessageSquare className="h-3.5 w-3.5" />
                  <span>Comments ({comments.length})</span>
                </div>
              </div>

              {commentsError && (
                <Callout tone="warning" role="alert" title="Could not load comments">
                  {commentsError}
                </Callout>
              )}

              {!commentsError && comments.length === 0 && !detailQuery.isLoading && (
                <EmptyState bordered>
                  No comments yet. Leave an update below without leaving Conduit.
                </EmptyState>
              )}

              {comments.length > 0 && (
                <div className="space-y-2">
                  {comments.map((cmt) => (
                    <Card key={cmt.id} asChild variant="inset" padding="md" className="space-y-1">
                      <article>
                        <div className="flex items-center justify-between gap-2 text-[11px]">
                          <span className="font-medium text-foreground">{cmt.author}</span>
                          <span className="text-muted-foreground">{formatTimestamp(cmt.created_at)}</span>
                        </div>
                        <div className="prose prose-invert prose-xs max-w-none text-xs leading-relaxed text-foreground/90 [&_a]:text-primary [&_a]:underline [&_code]:rounded [&_code]:bg-muted [&_code]:px-1">
                          <ReactMarkdown
                            remarkPlugins={[remarkGfm]}
                            components={{
                              a: ({ node: _node, ...props }) => (
                                <a {...props} target="_blank" rel="noreferrer" />
                              ),
                            }}
                          >
                            {cmt.body}
                          </ReactMarkdown>
                        </div>
                      </article>
                    </Card>
                  ))}
                </div>
              )}
            </section>
          )}
        </div>

        {/* Sticky Inline Comment Composer */}
        {canComment && (
          <form
            onSubmit={(e) => void handleSubmitComment(e)}
            className="border-t border-border bg-panel/95 p-3 space-y-2"
          >
            <textarea
              rows={2}
              value={state.commentDraft}
              onChange={(e) => dispatch({ type: 'set_comment_draft', draft: e.target.value })}
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                  e.preventDefault();
                  void handleSubmitComment();
                }
              }}
              placeholder={`Comment on ${displayKey} (⌘Enter to send)...`}
              aria-label="Story comment"
              className="w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring resize-y"
            />
            <div className="flex items-center justify-between">
              <span className="text-[10.5px] text-muted-foreground">
                Posts directly to {PROVIDER_LABELS[target.provider] ?? target.provider}
              </span>
              <Button
                type="submit"
                size="sm"
                disabled={state.submittingComment || !state.commentDraft.trim()}
              >
                {state.submittingComment ? (
                  <Spinner />
                ) : (
                  <Send className="h-3.5 w-3.5" />
                )}
                <span>Post Comment</span>
              </Button>
            </div>
          </form>
        )}
      </SidePanelContent>
    </Dialog>
  );
}
