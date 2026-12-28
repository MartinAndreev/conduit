import {
  AlertTriangle,
  Archive,
  Brain,
  Check,
  Eye,
  FileCode2,
  GitMerge,
  Inbox,
  Plus,
  Search,
  ShieldAlert,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input, Textarea } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { HintTooltip } from '@/shared/ui/tooltip';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  AuditSuggestionDTO,
  ProjectMemoryItemDTO,
  ProposalQueueItemDTO,
} from '@/shared/api/types';
import {
  useProjectMemory,
  type MemoryCategory,
  type MemoryInspectorTab,
} from '../hooks/useProjectMemory';

export interface ProjectMemoryInspectorViewProps {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  worktreeId?: string;
  fallbackRecords?: ProjectMemoryItemDTO[];
  fallbackProposals?: ProposalQueueItemDTO[];
  fallbackSuggestions?: AuditSuggestionDTO[];
  onOpenFile?: (path: string) => void;
}

const CATEGORIES: MemoryCategory[] = ['decision', 'convention', 'constraint', 'fact', 'gotcha'];

export function ProjectMemoryInspectorView({
  transport,
  projectId,
  threadId,
  worktreeId,
  fallbackRecords,
  fallbackProposals,
  fallbackSuggestions,
  onOpenFile,
}: ProjectMemoryInspectorViewProps) {
  const {
    state,
    dispatch,
    filteredRecords,
    proposals,
    suggestions,
    isBusy,
    isPreviewLoading,
    isExtracting,
    handleCreate,
    handleExtract,
    handleApprove,
    handleReject,
    handleMerge,
    handleArchive,
    handleDelete,
    handleConfirmSuggestion,
    handleDismissSuggestion,
    handleRunPreview,
  } = useProjectMemory({
    transport,
    projectId,
    threadId,
    worktreeId,
    fallbackRecords,
    fallbackProposals,
    fallbackSuggestions,
  });

  const {
    activeTab,
    searchQuery,
    categoryFilter,
    createOpen,
    newCategory,
    newContent,
    newSourcePath,
    selectedMergeIds,
    mergeOpen,
    mergeCategory,
    mergeContent,
    previewQuery,
    previewResult,
    confirmDeleteId,
    statusMessage,
  } = state;

  const tabs: Array<{ id: MemoryInspectorTab; label: string; icon: typeof Brain; count?: number }> = [
    { id: 'records', label: 'Records', icon: Brain, count: filteredRecords.length },
    { id: 'proposals', label: 'Review Queue', icon: Inbox, count: proposals.length },
    { id: 'audit', label: 'Audit Suggestions', icon: ShieldAlert, count: suggestions.length },
    { id: 'preview', label: 'Agent Preview', icon: Eye },
  ];

  const selectedMergeItems = proposals.filter((p) => selectedMergeIds.includes(p.record_id));

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* Header + 4-Tab Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-panel/60 px-4 py-2">
        <div className="flex items-center gap-2">
          <Brain className="h-4 w-4 text-violet-400" />
          <div>
            <div className="text-xs font-semibold text-foreground">Project Memory Inspector (Spec 012)</div>
            <div className="text-[10.5px] text-muted-foreground">
              Verified decisions, proposal review queue, audit suggestions &amp; agent prompt preview
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {statusMessage && (
            <span className="rounded bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[10.5px] text-emerald-200">
              {statusMessage}
            </span>
          )}
          {transport && projectId && (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={isExtracting || isBusy}
              onClick={handleExtract}
              title="Distill durable decisions, conventions, constraints, facts, and gotchas from this thread into Review Queue"
              className="h-7 gap-1 px-2.5 text-[11px]"
            >
              <Sparkles className={cn('h-3 w-3 text-violet-300', isExtracting && 'animate-pulse')} />
              <span>{isExtracting ? 'Extracting…' : 'Extract from Thread'}</span>
            </Button>
          )}
          <div className="inline-flex rounded-md border border-border bg-background/80 p-0.5 text-[11px]">
            {tabs.map(({ id, label, icon: Icon, count }) => (
              <button
                key={id}
                type="button"
                onClick={() => dispatch({ type: 'set_tab', tab: id })}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded px-2.5 py-1 font-medium cursor-pointer transition-colors',
                  activeTab === id
                    ? 'bg-accent text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <Icon className="h-3 w-3" />
                <span>{label}</span>
                {count !== undefined && count > 0 && (
                  <span
                    className={cn(
                      'rounded-full px-1.5 font-mono text-[9.5px]',
                      id === 'proposals' || id === 'audit'
                        ? 'bg-amber-500/20 text-amber-300'
                        : 'bg-secondary text-muted-foreground',
                    )}
                  >
                    {count}
                  </span>
                )}
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* Tab Body */}
      <div className="flex-1 overflow-y-auto p-4">
        {/* 1. Active & Searchable Memory Records */}
        {activeTab === 'records' && (
          <div className="mx-auto max-w-4xl space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative flex-1 min-w-[200px]">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={searchQuery}
                  onChange={(e) => dispatch({ type: 'set_search', query: e.target.value })}
                  placeholder="Search verified project memory..."
                  className="h-8 pl-8 text-xs"
                />
              </div>

              <Select
                value={categoryFilter}
                onValueChange={(v) => dispatch({ type: 'set_category_filter', category: v as 'all' | MemoryCategory })}
              >
                <SelectTrigger className="h-8 w-36 text-xs">
                  <SelectValue placeholder="Category" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All categories</SelectItem>
                  {CATEGORIES.map((c) => (
                    <SelectItem key={c} value={c}>
                      {c}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Button
                size="sm"
                onClick={() => dispatch({ type: 'toggle_create' })}
                className="h-8 text-xs"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>Add Memory</span>
              </Button>
            </div>

            {createOpen && (
              <div className="rounded-lg border border-primary/40 bg-card p-3 space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-foreground">New Human-Verified Memory Record</span>
                  <button
                    type="button"
                    onClick={() => dispatch({ type: 'toggle_create', open: false })}
                    className="text-muted-foreground hover:text-foreground cursor-pointer"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <Select
                    value={newCategory}
                    onValueChange={(v) => dispatch({ type: 'set_new_category', category: v as MemoryCategory })}
                  >
                    <SelectTrigger className="h-7 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {CATEGORIES.map((c) => (
                        <SelectItem key={c} value={c}>
                          {c}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <Input
                    value={newSourcePath}
                    onChange={(e) => dispatch({ type: 'set_new_source_path', path: e.target.value })}
                    placeholder="Optional source file path (e.g. cmd/conduit/daemon.go)"
                    className="h-7 font-mono text-[11px]"
                  />
                </div>
                <Textarea
                  rows={3}
                  value={newContent}
                  onChange={(e) => dispatch({ type: 'set_new_content', content: e.target.value })}
                  placeholder="Describe the architectural decision, convention, constraint, fact, or gotcha..."
                  className="text-xs"
                />
                <div className="flex justify-end gap-2">
                  <Button size="sm" variant="ghost" onClick={() => dispatch({ type: 'toggle_create', open: false })}>
                    Cancel
                  </Button>
                  <Button
                    size="sm"
                    disabled={isBusy || !newContent.trim()}
                    onClick={handleCreate}
                  >
                    Save Active Record
                  </Button>
                </div>
              </div>
            )}

            {filteredRecords.length === 0 ? (
              <div className="rounded-lg border border-dashed border-border py-10 text-center text-xs text-muted-foreground">
                No project memory records match your filter.
              </div>
            ) : (
              <div className="space-y-2">
                {filteredRecords.map((rec) => (
                  <div
                    key={rec.id}
                    className="rounded-lg border border-border/80 bg-card/80 p-3 space-y-2"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge variant="info">{rec.category}</Badge>
                        <Badge variant={rec.status === 'active' ? 'success' : 'secondary'}>{rec.status}</Badge>
                        <Badge variant="outline" className="font-mono text-[9.5px]">
                          {rec.trust}
                        </Badge>
                        {rec.approved && <Badge variant="success">verified</Badge>}
                        <span className="font-mono text-[10px] text-muted-foreground">
                          v{rec.version} · {formatRelativeTime(rec.updated_at)}
                        </span>
                      </div>

                      <div className="flex items-center gap-1 shrink-0">
                        {rec.status === 'active' && (
                          <HintTooltip label="Archive record">
                            <Button
                              size="icon-sm"
                              variant="ghost"
                              disabled={isBusy}
                              aria-label={`Archive ${rec.id}`}
                              onClick={() => handleArchive(rec)}
                            >
                              <Archive className="h-3.5 w-3.5 text-muted-foreground hover:text-amber-300" />
                            </Button>
                          </HintTooltip>
                        )}

                        {confirmDeleteId === rec.id ? (
                          <div className="flex items-center gap-1 rounded border border-destructive/40 bg-destructive/10 px-1.5 py-0.5">
                            <span className="text-[10px] text-rose-200">Tombstone?</span>
                            <Button
                              size="sm"
                              variant="destructive"
                              className="h-5 px-1.5 text-[10px]"
                              disabled={isBusy}
                              onClick={() => handleDelete(rec)}
                            >
                              Confirm
                            </Button>
                            <button
                              type="button"
                              onClick={() => dispatch({ type: 'set_confirm_delete', recordId: null })}
                              className="text-muted-foreground hover:text-foreground cursor-pointer"
                            >
                              <X className="h-3 w-3" />
                            </button>
                          </div>
                        ) : (
                          <HintTooltip label="Hard-delete content (tombstone + receipt)">
                            <Button
                              size="icon-sm"
                              variant="ghost"
                              disabled={isBusy}
                              aria-label={`Delete ${rec.id}`}
                              onClick={() => dispatch({ type: 'set_confirm_delete', recordId: rec.id })}
                            >
                              <Trash2 className="h-3.5 w-3.5 text-muted-foreground hover:text-destructive" />
                            </Button>
                          </HintTooltip>
                        )}
                      </div>
                    </div>

                    <p className="text-xs leading-relaxed text-foreground/95 whitespace-pre-wrap">{rec.content}</p>

                    {rec.sources && rec.sources.length > 0 && (
                      <div className="flex flex-wrap gap-1.5 pt-0.5">
                        {rec.sources.map((src, idx) => (
                          <span
                            key={idx}
                            className="inline-flex items-center gap-1 rounded border border-border/70 bg-panel px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
                          >
                            {src.kind === 'file' && src.path ? (
                              <button
                                type="button"
                                onClick={() => onOpenFile?.(src.path!)}
                                className="inline-flex items-center gap-1 text-sky-300 hover:underline cursor-pointer"
                              >
                                <FileCode2 className="h-2.5 w-2.5" />
                                <span>{src.path}</span>
                              </button>
                            ) : (
                              <span>
                                {src.kind}: {src.ref || src.path}
                              </span>
                            )}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {/* 2. Proposals Review Queue (Approve / Reject / Merge) */}
        {activeTab === 'proposals' && (
          <div className="mx-auto max-w-4xl space-y-3">
            <div className="flex items-center justify-between gap-2">
              <div className="text-xs text-muted-foreground">
                Agent-proposed memories stay isolated until a human approves or merges the exact version.
              </div>
              {selectedMergeItems.length >= 2 && (
                <Button
                  size="sm"
                  variant="default"
                  onClick={() =>
                    dispatch({
                      type: 'open_merge_modal',
                      initialCategory: (selectedMergeItems[0].category as MemoryCategory) || 'decision',
                      initialContent: selectedMergeItems.map((it) => it.content).join('\n\n'),
                    })
                  }
                >
                  <GitMerge className="h-3.5 w-3.5" />
                  <span>Merge Selected ({selectedMergeItems.length})</span>
                </Button>
              )}
            </div>

            {mergeOpen && (
              <div className="rounded-lg border border-primary/50 bg-card p-3 space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-foreground">
                    Merge {selectedMergeItems.length} Proposals into One Verified Record
                  </span>
                  <button
                    type="button"
                    onClick={() => dispatch({ type: 'close_merge_modal' })}
                    className="text-muted-foreground hover:text-foreground cursor-pointer"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
                <Select
                  value={mergeCategory}
                  onValueChange={(v) => dispatch({ type: 'set_merge_category', category: v as MemoryCategory })}
                >
                  <SelectTrigger className="h-7 w-40 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {CATEGORIES.map((c) => (
                      <SelectItem key={c} value={c}>
                        {c}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Textarea
                  rows={4}
                  value={mergeContent}
                  onChange={(e) => dispatch({ type: 'set_merge_content', content: e.target.value })}
                  className="text-xs"
                />
                <div className="flex justify-end gap-2">
                  <Button size="sm" variant="ghost" onClick={() => dispatch({ type: 'close_merge_modal' })}>
                    Cancel
                  </Button>
                  <Button
                    size="sm"
                    disabled={isBusy || !mergeContent.trim()}
                    onClick={() => handleMerge(selectedMergeItems)}
                  >
                    <GitMerge className="h-3.5 w-3.5" />
                    <span>Apply Merge</span>
                  </Button>
                </div>
              </div>
            )}

            {proposals.length === 0 ? (
              <div className="rounded-lg border border-dashed border-border py-10 text-center text-xs text-muted-foreground">
                Review queue is empty — no pending agent proposals.
              </div>
            ) : (
              <div className="space-y-2">
                {proposals.map((item) => {
                  const checked = selectedMergeIds.includes(item.record_id);
                  return (
                    <div
                      key={item.record_id}
                      className={cn(
                        'rounded-lg border p-3 space-y-2 transition-colors',
                        checked ? 'border-primary/60 bg-primary/5' : 'border-border/80 bg-card/80',
                      )}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <input
                            type="checkbox"
                            checked={checked}
                            aria-label={`Select proposal ${item.record_id} for merge`}
                            onChange={() => dispatch({ type: 'toggle_merge_select', recordId: item.record_id })}
                            className="accent-primary cursor-pointer"
                          />
                          <Badge variant="info">{item.category}</Badge>
                          <Badge variant="warning">{item.trust}</Badge>
                          {item.no_source && (
                            <Badge variant="destructive" className="gap-1">
                              <AlertTriangle className="h-2.5 w-2.5" />
                              No source
                            </Badge>
                          )}
                          {item.duplicates && item.duplicates.length > 0 && (
                            <Badge variant="warning">Duplicate ({item.duplicates.length})</Badge>
                          )}
                          {item.merge_hints && item.merge_hints.length > 0 && (
                            <Badge variant="secondary">Merge hint ({item.merge_hints.length})</Badge>
                          )}
                          <span className="font-mono text-[10px] text-muted-foreground">
                            v{item.version} · {formatRelativeTime(item.created_at)}
                          </span>
                        </div>

                        <div className="flex items-center gap-1.5 shrink-0">
                          <Button
                            size="sm"
                            variant="success"
                            className="h-6 px-2 text-[10.5px]"
                            disabled={isBusy}
                            onClick={() => handleApprove(item)}
                          >
                            <Check className="h-3 w-3" />
                            <span>Approve</span>
                          </Button>
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-6 px-2 text-[10.5px] text-rose-300 hover:text-rose-200"
                            disabled={isBusy}
                            onClick={() => handleReject(item)}
                          >
                            <X className="h-3 w-3" />
                            <span>Reject</span>
                          </Button>
                        </div>
                      </div>

                      <p className="text-xs leading-relaxed text-foreground/95 whitespace-pre-wrap">{item.content}</p>
                      <div className="font-mono text-[9.5px] text-muted-foreground/70">
                        version: {item.version_id} · hash: {item.content_hash.slice(0, 14)}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}

        {/* 3. Agent Audit Suggestions (Confirm / Dismiss) */}
        {activeTab === 'audit' && (
          <div className="mx-auto max-w-4xl space-y-3">
            <div className="text-xs text-muted-foreground">
              Pending archive or delete recommendations from <code className="font-mono text-violet-300">conduit memory audit</code>. A human must confirm every change.
            </div>
            {suggestions.length === 0 ? (
              <div className="rounded-lg border border-dashed border-border py-10 text-center text-xs text-muted-foreground">
                No pending audit suggestions.
              </div>
            ) : (
              <div className="space-y-2">
                {suggestions.map((sug) => (
                  <div
                    key={sug.review_id}
                    className="rounded-lg border border-amber-500/30 bg-amber-500/[0.04] p-3 space-y-2"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge variant={sug.action === 'delete' ? 'destructive' : 'warning'}>
                          suggest {sug.action}
                        </Badge>
                        <Badge variant="info">{sug.category}</Badge>
                        <span className="font-mono text-[10.5px] text-muted-foreground">
                          record {sug.record_id} (v{sug.record_version}) · by @{sug.reviewer}
                        </span>
                      </div>

                      <div className="flex items-center gap-1.5 shrink-0">
                        <Button
                          size="sm"
                          variant={sug.action === 'delete' ? 'destructive' : 'default'}
                          className="h-6 px-2 text-[10.5px]"
                          disabled={isBusy}
                          onClick={() => handleConfirmSuggestion(sug)}
                        >
                          <Check className="h-3 w-3" />
                          <span>Confirm {sug.action}</span>
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[10.5px]"
                          disabled={isBusy}
                          onClick={() => handleDismissSuggestion(sug)}
                        >
                          Dismiss
                        </Button>
                      </div>
                    </div>

                    <p className="text-xs text-foreground/90">{sug.reason}</p>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {/* 4. "What will the agent receive?" Preview */}
        {activeTab === 'preview' && (
          <div className="mx-auto max-w-4xl space-y-3">
            <form
              className="flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault();
                handleRunPreview();
              }}
            >
              <Input
                value={previewQuery}
                onChange={(e) => dispatch({ type: 'set_preview_query', query: e.target.value })}
                placeholder="Enter a task prompt or search terms to simulate what the agent receives..."
                className="h-8 flex-1 text-xs"
              />
              <Button type="submit" size="sm" disabled={isPreviewLoading} className="h-8 text-xs">
                <Sparkles className="h-3.5 w-3.5" />
                <span>{isPreviewLoading ? 'Composing...' : 'Preview Context'}</span>
              </Button>
            </form>

            {previewResult ? (
              <div className="space-y-3">
                <div className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-panel/70 px-3 py-2 text-xs">
                  <Badge variant={previewResult.kind === 'composed' ? 'success' : 'secondary'}>
                    {previewResult.kind}
                  </Badge>
                  <span className="font-mono text-[11px] text-foreground">
                    {previewResult.tokens} / {previewResult.memory_budget || '∞'} tokens
                  </span>
                  <span className="text-muted-foreground">·</span>
                  <span className="text-[11px] text-emerald-300">
                    {previewResult.items.length} admitted
                  </span>
                  <span className="text-muted-foreground">·</span>
                  <span className="text-[11px] text-amber-300">
                    {previewResult.exclusions.length} excluded
                  </span>
                  {previewResult.reason && (
                    <span className="text-[11px] text-muted-foreground ml-auto">{previewResult.reason}</span>
                  )}
                </div>

                {previewResult.rendered_text ? (
                  <div className="rounded-lg border border-border bg-[#0d1018] overflow-hidden">
                    <div className="border-b border-border/70 px-3 py-1.5 text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                      Rendered Redacted Context Block (Sent to Agent)
                    </div>
                    <pre className="max-h-72 overflow-auto p-3 font-mono text-[11px] leading-relaxed text-foreground/90 whitespace-pre-wrap">
                      {previewResult.rendered_text}
                    </pre>
                  </div>
                ) : (
                  <div className="rounded-lg border border-dashed border-border p-4 text-center text-xs text-muted-foreground">
                    No memory records admitted for this query.
                  </div>
                )}

                {previewResult.exclusions.length > 0 && (
                  <div className="rounded-lg border border-border/80 bg-card/70 p-3 space-y-1.5">
                    <div className="text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                      Excluded Candidates ({previewResult.exclusions.length})
                    </div>
                    {previewResult.exclusions.map((ex, i) => (
                      <div key={i} className="flex items-center justify-between gap-2 text-[11px]">
                        <span className="font-mono text-muted-foreground">{ex.record_id || '(withheld)'}</span>
                        <Badge variant="outline" className="text-[9.5px]">
                          {ex.stage}: {ex.kind}
                        </Badge>
                        <span className="flex-1 truncate text-muted-foreground">{ex.reason}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <div className="rounded-lg border border-dashed border-border py-10 text-center text-xs text-muted-foreground">
                Run a preview to inspect the exact redacted Project Memory block, token budget, and exclusions that Conduit will inject into the next agent turn.
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
