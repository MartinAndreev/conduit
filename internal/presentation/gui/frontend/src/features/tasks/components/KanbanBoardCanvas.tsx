import { useMemo, useState } from 'react';
import {
  ArrowRight,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  Clock,
  ExternalLink,
  FolderKanban,
  GitPullRequest,
  History,
  ListChecks,
  Pencil,
  Plus,
  User,
  Users,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { cn } from '@/shared/lib/utils';
import type { BotGroupDTO, EffectiveBotProfile } from '@/shared/api/types';
import type { KanbanBoardCardDTO, KanbanStatus } from '../api/types';
import type { KanbanGroupingMode, ProjectSwimlane } from '../hooks/useTasksHub';

export interface BoardColumnDef {
  id: string;
  title: string;
  canonicalStatus: KanbanStatus;
  dot: string;
  native?: boolean;
}

export const KANBAN_COLUMNS: ReadonlyArray<BoardColumnDef> = [
  { id: 'backlog', title: 'Backlog', canonicalStatus: 'backlog', dot: 'bg-slate-400' },
  { id: 'in_progress', title: 'In Progress', canonicalStatus: 'in_progress', dot: 'bg-amber-400' },
  { id: 'in_review', title: 'In Review', canonicalStatus: 'in_review', dot: 'bg-sky-400' },
  { id: 'done', title: 'Done', canonicalStatus: 'done', dot: 'bg-violet-400' },
];

const CANONICAL_ORDER: Record<KanbanStatus, number> = {
  backlog: 0,
  in_progress: 1,
  in_review: 2,
  done: 3,
};

const CANONICAL_DOT: Record<KanbanStatus, string> = {
  backlog: 'bg-slate-400',
  in_progress: 'bg-amber-400',
  in_review: 'bg-sky-400',
  done: 'bg-violet-400',
};

function nativeStatusSubRank(canonical: KanbanStatus, title: string): number {
  const lower = title.toLowerCase();
  if (canonical === 'backlog') {
    if (lower.includes('triage')) return 0;
    if (lower.includes('backlog')) return 1;
    if (lower.includes('todo') || lower.includes('to do') || lower.includes('open') || lower.includes('selected')) return 2;
    return 3;
  }
  if (canonical === 'in_progress') {
    if (lower.includes('progress')) return 0;
    return 1;
  }
  if (canonical === 'in_review') {
    if (lower.includes('review')) return 0;
    if (lower.includes('qa') || lower.includes('test')) return 1;
    return 2;
  }
  if (lower.includes('done') || lower.includes('complete') || lower.includes('closed')) return 0;
  if (lower.includes('cancel') || lower.includes('duplicate')) return 2;
  return 1;
}

export function buildBoardColumns(cards: KanbanBoardCardDTO[], useNativeColumns: boolean): BoardColumnDef[] {
  if (!useNativeColumns || cards.length === 0) {
    return [...KANBAN_COLUMNS];
  }
  const byKey = new Map<string, BoardColumnDef>();
  for (const card of cards) {
    const label = (card.status_label || '').trim() || (KANBAN_COLUMNS.find((c) => c.canonicalStatus === card.status)?.title ?? 'Backlog');
    const key = label.toLowerCase();
    if (!byKey.has(key)) {
      byKey.set(key, {
        id: label,
        title: label,
        canonicalStatus: card.status,
        dot: CANONICAL_DOT[card.status] ?? 'bg-slate-400',
        native: true,
      });
    }
  }
  const cols = Array.from(byKey.values());
  cols.sort((a, b) => {
    const ca = CANONICAL_ORDER[a.canonicalStatus] ?? 0;
    const cb = CANONICAL_ORDER[b.canonicalStatus] ?? 0;
    if (ca !== cb) return ca - cb;
    const sa = nativeStatusSubRank(a.canonicalStatus, a.title);
    const sb = nativeStatusSubRank(b.canonicalStatus, b.title);
    if (sa !== sb) return sa - sb;
    return a.title.localeCompare(b.title);
  });
  return cols;
}

function cardMatchesColumn(card: KanbanBoardCardDTO, col: BoardColumnDef): boolean {
  if (!col.native) {
    return card.status === col.canonicalStatus;
  }
  const label = (card.status_label || '').trim() || (KANBAN_COLUMNS.find((c) => c.canonicalStatus === card.status)?.title ?? 'Backlog');
  return label.toLowerCase() === col.title.toLowerCase();
}

function PriorityBars({ priority }: { priority: number }) {
  const clamped = Math.min(4, Math.max(1, priority || 3));
  const filled = 5 - clamped;
  return (
    <span className="inline-flex items-end gap-[2px] h-3 shrink-0" title={`Priority P${clamped}`}>
      {[1, 2, 3].map((idx) => (
        <span
          key={idx}
          style={{ height: `${idx * 3 + 2}px` }}
          className={cn(
            'w-[2.5px] rounded-[1px]',
            idx <= filled ? (clamped === 1 ? 'bg-amber-400' : 'bg-muted-foreground') : 'bg-border',
          )}
        />
      ))}
    </span>
  );
}

function CIPill({ ciStatus }: { ciStatus?: string }) {
  if (!ciStatus || ciStatus === 'unknown') return null;
  if (ciStatus === 'passing') {
    return <CheckCircle2 className="h-3 w-3 text-emerald-400 shrink-0" />;
  }
  if (ciStatus === 'failing') {
    return <CircleAlert className="h-3 w-3 text-rose-400 shrink-0" />;
  }
  return <Clock className="h-3 w-3 text-amber-400 shrink-0" />;
}

interface DragPayload {
  cardId: string;
  projectId: string;
  sourceStatus: KanbanStatus;
  sourceLabel?: string;
}

export interface KanbanBoardCanvasProps {
  cards: KanbanBoardCardDTO[];
  swimlanes: ProjectSwimlane[];
  bots?: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  grouping: KanbanGroupingMode;
  isGlobalScope: boolean;
  useNativeColumns?: boolean;
  collapsedLanes: Record<string, boolean>;
  canMutate: boolean;
  openingCardId?: string | null;
  onToggleLane: (projectId: string) => void;
  onMoveCard: (card: KanbanBoardCardDTO, targetStatus: KanbanStatus, targetNativeStatus?: string) => void;
  onEditCard?: (card: KanbanBoardCardDTO) => void;
  onViewStory?: (card: KanbanBoardCardDTO) => void;
  onOpenCardThread: (card: KanbanBoardCardDTO) => void;
  onQuickCreateCard?: (projectId: string | undefined, status: KanbanStatus) => void;
}

export function KanbanBoardCanvas({
  cards,
  swimlanes,
  bots = [],
  groups = [],
  grouping,
  isGlobalScope,
  useNativeColumns = false,
  collapsedLanes,
  canMutate,
  openingCardId,
  onToggleLane,
  onMoveCard,
  onEditCard,
  onViewStory,
  onOpenCardThread,
  onQuickCreateCard,
}: KanbanBoardCanvasProps) {
  const [dragging, setDragging] = useState<DragPayload | null>(null);
  const [dropTargetKey, setDropTargetKey] = useState<string | null>(null);

  const boardColumns = useMemo(
    () => buildBoardColumns(cards, useNativeColumns),
    [cards, useNativeColumns],
  );

  const botByHandle = useMemo(() => {
    const map = new Map<string, EffectiveBotProfile>();
    for (const b of bots) {
      map.set(`@${b.id.toLowerCase()}`, b);
      map.set(b.id.toLowerCase(), b);
    }
    return map;
  }, [bots]);

  const groupByHandle = useMemo(() => {
    const map = new Map<string, BotGroupDTO>();
    for (const g of groups) {
      map.set(`@${g.id.toLowerCase()}`, g);
      map.set(g.id.toLowerCase(), g);
    }
    return map;
  }, [groups]);

  const handleDragStart = (e: React.DragEvent, card: KanbanBoardCardDTO) => {
    if (!canMutate) return;
    const payload: DragPayload = {
      cardId: card.id,
      projectId: card.project_id,
      sourceStatus: card.status,
      sourceLabel: card.status_label,
    };
    setDragging(payload);
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('application/json', JSON.stringify(payload));
  };

  const handleDragEnd = () => {
    setDragging(null);
    setDropTargetKey(null);
  };

  const handleDrop = (
    e: React.DragEvent,
    col: BoardColumnDef,
    laneProjectId?: string,
  ) => {
    e.preventDefault();
    setDropTargetKey(null);
    let payload: DragPayload | null = dragging;
    if (!payload) {
      try {
        payload = JSON.parse(e.dataTransfer.getData('application/json')) as DragPayload;
      } catch {
        payload = null;
      }
    }
    setDragging(null);
    if (!payload) return;
    if (laneProjectId && payload.projectId !== laneProjectId) {
      // Prevent accidental cross-project card drops in swimlane mode.
      return;
    }
    if (col.native) {
      if ((payload.sourceLabel || '').toLowerCase() === col.title.toLowerCase()) return;
    } else if (payload.sourceStatus === col.canonicalStatus) {
      return;
    }
    const found = cards.find((c) => c.id === payload.cardId && c.project_id === payload.projectId);
    if (found) {
      onMoveCard(found, col.canonicalStatus, col.native ? col.title : undefined);
    }
  };

  const renderCard = (card: KanbanBoardCardDTO, showProjectPill: boolean) => {
    const isOpening = openingCardId === card.id;
    const todo = card.todo_progress;
    const todoPct = todo && todo.total > 0 ? Math.round((todo.done / todo.total) * 100) : 0;

    return (
      <div
        key={`${card.project_id}:${card.id}`}
        draggable={canMutate}
        onDragStart={(e) => handleDragStart(e, card)}
        onDragEnd={handleDragEnd}
        className={cn(
          'group rounded-lg border border-border/75 bg-card p-2.5 space-y-2 transition-all hover:border-primary/45',
          canMutate && 'cursor-grab active:cursor-grabbing',
          dragging?.cardId === card.id && 'opacity-50 ring-1 ring-primary/50',
        )}
      >
        {/* Top Row: Key + Source + Project Pill + Priority + Edit */}
        <div className="flex items-center justify-between gap-1.5">
          <div className="flex items-center gap-1.5 min-w-0">
            <span className="font-mono text-[10.5px] font-medium text-muted-foreground shrink-0">
              {card.key}
            </span>
            {card.source !== 'local' && (
              <Badge variant="outline" className="h-4 px-1 text-[9px] uppercase tracking-wider">
                {card.source}
              </Badge>
            )}
            {showProjectPill && card.project_name && (
              <Badge
                variant="secondary"
                className="h-4 max-w-[110px] truncate px-1.5 text-[9.5px] font-medium"
                title={card.project_name}
              >
                {card.project_name}
              </Badge>
            )}
            {!useNativeColumns &&
              card.status_label &&
              card.status_label.toLowerCase() !==
                (KANBAN_COLUMNS.find((c) => c.canonicalStatus === card.status)?.title.toLowerCase() ?? '') && (
                <Badge
                  variant="outline"
                  className="h-4 max-w-[90px] truncate px-1 text-[9px] text-muted-foreground"
                  title={`Provider status: ${card.status_label}`}
                >
                  {card.status_label}
                </Badge>
              )}
          </div>
          <div className="flex items-center gap-1 shrink-0">
            <PriorityBars priority={card.priority} />
            {canMutate && !card.read_only && onEditCard && (
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  onEditCard(card);
                }}
                aria-label={`Edit ${card.key}`}
                className="opacity-0 group-hover:opacity-100 focus:opacity-100 rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground transition-opacity cursor-pointer"
              >
                <Pencil className="h-3 w-3" />
              </button>
            )}
          </div>
        </div>

        {/* Card Title (click to open unified Story Viewer) */}
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            onViewStory?.(card);
          }}
          className="block w-full text-left text-xs font-medium text-foreground leading-snug break-words hover:text-primary transition-colors cursor-pointer"
        >
          {card.title}
        </button>

        {/* Operational Overlays: TODO Progress, PR/CI, Handover */}
        {(todo || card.pr || (card.handover_count ?? 0) > 0) && (
          <div className="space-y-1.5 pt-0.5">
            {todo && todo.total > 0 && (
              <div className="space-y-1">
                <div className="flex items-center justify-between text-[10px] text-muted-foreground">
                  <span className="inline-flex items-center gap-1">
                    <ListChecks className="h-3 w-3 text-emerald-400" />
                    <span>
                      TODOs {todo.done}/{todo.total}
                    </span>
                    {todo.blocked > 0 && (
                      <span className="text-rose-400">({todo.blocked} blocked)</span>
                    )}
                  </span>
                  <span className="font-mono">{todoPct}%</span>
                </div>
                <div className="h-1 w-full rounded-full bg-muted overflow-hidden">
                  <div
                    className="h-full rounded-full bg-emerald-500/80 transition-all"
                    style={{ width: `${todoPct}%` }}
                  />
                </div>
              </div>
            )}

            <div className="flex flex-wrap items-center gap-1.5">
              {card.pr && (
                <a
                  href={card.pr.url || '#'}
                  target="_blank"
                  rel="noreferrer"
                  onClick={(e) => {
                    e.stopPropagation();
                    if (!card.pr?.url) e.preventDefault();
                  }}
                  className="inline-flex items-center gap-1 rounded border border-border/80 bg-background/70 px-1.5 py-0.5 text-[10px] text-foreground/90 hover:border-primary/50"
                  title={card.pr.title}
                >
                  <GitPullRequest className="h-3 w-3 text-sky-400" />
                  <span className="font-mono">
                    {card.pr.number ? `#${card.pr.number}` : card.pr.external_id || 'PR'}
                  </span>
                  <CIPill ciStatus={card.pr.ci_status} />
                </a>
              )}

              {(card.handover_count ?? 0) > 0 && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <span className="inline-flex items-center gap-1 rounded border border-border/80 bg-background/70 px-1.5 py-0.5 text-[10px] text-muted-foreground">
                      <History className="h-3 w-3 text-violet-400" />
                      <span>{card.handover_count} handover</span>
                    </span>
                  </TooltipTrigger>
                  <TooltipContent side="top" className="max-w-xs">
                    {card.latest_handover_summary || 'Thread handover checkpoint recorded'}
                  </TooltipContent>
                </Tooltip>
              )}
            </div>
          </div>
        )}

        {/* Footer: Labels + External URL + Quick Move + 1-Click Thread Open */}
        <div className="flex items-center justify-between gap-2 pt-1 border-t border-border/40">
          <div className="flex flex-wrap items-center gap-1 min-w-0">
            {(card.labels ?? []).slice(0, 2).map((lbl) => (
              <Badge key={lbl} variant="secondary" className="text-[9.5px] px-1.5 py-0">
                {lbl}
              </Badge>
            ))}
            {card.assignee && (() => {
              const norm = card.assignee.trim().toLowerCase();
              const matchedBot = botByHandle.get(norm);
              const matchedGroup = groupByHandle.get(norm);
              if (matchedBot) {
                return (
                  <span
                    className="inline-flex items-center gap-1 rounded-full border border-primary/30 bg-primary/10 px-1.5 py-0.5 text-[9.5px] font-medium text-primary max-w-[105px] truncate"
                    title={`${matchedBot.name} (@${matchedBot.id})`}
                  >
                    <Bot className="h-2.5 w-2.5 shrink-0" />
                    <span className="truncate">{matchedBot.name || `@${matchedBot.id}`}</span>
                  </span>
                );
              }
              if (matchedGroup) {
                return (
                  <span
                    className="inline-flex items-center gap-1 rounded-full border border-violet-500/30 bg-violet-500/10 px-1.5 py-0.5 text-[9.5px] font-medium text-violet-300 max-w-[105px] truncate"
                    title={`${matchedGroup.name} (@${matchedGroup.id})`}
                  >
                    <Users className="h-2.5 w-2.5 shrink-0" />
                    <span className="truncate">{matchedGroup.name || `@${matchedGroup.id}`}</span>
                  </span>
                );
              }
              return (
                <span
                  className="inline-flex items-center gap-1 rounded-full border border-border/70 bg-background/60 px-1.5 py-0.5 text-[9.5px] text-muted-foreground max-w-[96px] truncate"
                  title={card.assignee === 'human' ? 'Me (Human)' : card.assignee}
                >
                  <User className="h-2.5 w-2.5 shrink-0" />
                  <span className="truncate">
                    {card.assignee === 'human' ? 'Me' : card.assignee}
                  </span>
                </span>
              );
            })()}
          </div>

          <div className="flex items-center gap-1 shrink-0">
            {card.external_url && (
              <a
                href={card.external_url}
                target="_blank"
                rel="noreferrer"
                onClick={(e) => e.stopPropagation()}
                className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
                aria-label={`Open ${card.key} externally`}
              >
                <ExternalLink className="h-3 w-3" />
              </a>
            )}
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  size="sm"
                  variant={card.linked_thread ? 'secondary' : 'ghost'}
                  className="h-6 px-2 text-[10.5px] gap-1"
                  disabled={isOpening}
                  onClick={(e) => {
                    e.stopPropagation();
                    onOpenCardThread(card);
                  }}
                >
                  <span>{card.linked_thread ? 'Thread' : 'Start'}</span>
                  <ArrowRight className="h-3 w-3" />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="left">
                {card.linked_thread
                  ? `Open linked thread: ${card.linked_thread.title}`
                  : 'Create 1:1 Task Thread & Worktree'}
              </TooltipContent>
            </Tooltip>
          </div>
        </div>
      </div>
    );
  };

  const renderColumn = (
    col: BoardColumnDef,
    colCards: KanbanBoardCardDTO[],
    laneProjectId?: string,
    compact = false,
  ) => {
    const dropKey = `${laneProjectId ?? 'unified'}:${col.id}`;
    const isDropOver = dropTargetKey === dropKey;
    const isInvalidProjectDrop = Boolean(
      dragging && laneProjectId && dragging.projectId !== laneProjectId,
    );

    return (
      <div
        key={dropKey}
        onDragOver={(e) => {
          if (!canMutate || isInvalidProjectDrop) return;
          e.preventDefault();
          e.dataTransfer.dropEffect = 'move';
          if (dropTargetKey !== dropKey) setDropTargetKey(dropKey);
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
            setDropTargetKey((prev) => (prev === dropKey ? null : prev));
          }
        }}
        onDrop={(e) => handleDrop(e, col, laneProjectId)}
        className={cn(
          'flex flex-col rounded-xl border border-border/80 bg-panel/45 overflow-hidden transition-colors',
          compact ? 'min-h-[150px]' : 'h-full min-h-[340px]',
          boardColumns.length > 4 && 'min-w-[270px] shrink-0 flex-1',
          isDropOver && 'border-primary/70 bg-primary/5 ring-1 ring-primary/40',
        )}
      >
        <div className="flex items-center justify-between border-b border-border/70 px-3 py-2">
          <span className="flex items-center gap-2 text-xs font-semibold text-foreground truncate">
            <span className={cn('h-2 w-2 rounded-full shrink-0', col.dot)} />
            <span className="truncate">{col.title}</span>
          </span>
          <div className="flex items-center gap-1 shrink-0">
            <Badge variant="secondary" className="font-mono text-[10px]">
              {colCards.length}
            </Badge>
            {canMutate && onQuickCreateCard && !col.native && (
              <button
                type="button"
                onClick={() => onQuickCreateCard(laneProjectId, col.canonicalStatus)}
                aria-label={`Add card to ${col.title}`}
                className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <Plus className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
        </div>
        <div className="flex-1 overflow-y-auto p-2 space-y-2">
          {colCards.length === 0 ? (
            <div className="flex h-20 items-center justify-center rounded-lg border border-dashed border-border/60 text-[11px] text-muted-foreground/70">
              Drop cards here
            </div>
          ) : (
            colCards.map((card) => renderCard(card, !laneProjectId && isGlobalScope))
          )}
        </div>
      </div>
    );
  };

  // Grouped by Project Swimlanes View (CON-16)
  if (grouping === 'project') {
    if (swimlanes.length === 0) {
      return (
        <div className="flex h-full items-center justify-center p-8 text-xs text-muted-foreground">
          No projects or cards match the current filter.
        </div>
      );
    }

    return (
      <div className="space-y-4 p-4" data-testid="kanban-swimlanes">
        {swimlanes.map((lane) => {
          const collapsed = Boolean(collapsedLanes[lane.projectId]);
          return (
            <section
              key={lane.projectId}
              aria-label={`Project swimlane ${lane.projectName}`}
              className="rounded-xl border border-border/80 bg-panel/25 overflow-hidden"
            >
              <div className="flex items-center justify-between border-b border-border/70 bg-panel/60 px-3.5 py-2">
                <button
                  type="button"
                  onClick={() => onToggleLane(lane.projectId)}
                  className="flex items-center gap-2 text-xs font-semibold text-foreground hover:text-primary cursor-pointer"
                >
                  {collapsed ? (
                    <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />
                  ) : (
                    <ChevronDown className="h-3.5 w-3.5 text-muted-foreground" />
                  )}
                  <FolderKanban className="h-3.5 w-3.5 text-primary/80" />
                  <span>{lane.projectName}</span>
                  <Badge variant="secondary" className="font-mono text-[10px]">
                    {lane.cards.length}
                  </Badge>
                </button>
                {canMutate && onQuickCreateCard && (
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-6 px-2 text-[11px]"
                    onClick={() => onQuickCreateCard(lane.projectId, 'backlog')}
                  >
                    <Plus className="h-3 w-3" />
                    <span>Add card</span>
                  </Button>
                )}
              </div>

              {!collapsed && (
                <div
                  className={cn(
                    boardColumns.length > 4
                      ? 'flex gap-3 p-3 overflow-x-auto'
                      : 'grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3 p-3',
                  )}
                >
                  {boardColumns.map((col) =>
                    renderColumn(
                      col,
                      lane.cards.filter((c) => cardMatchesColumn(c, col)),
                      lane.projectId,
                      true,
                    ),
                  )}
                </div>
              )}
            </section>
          );
        })}
      </div>
    );
  }

  // Unified Board View (all projects combined or single-project scope)
  return (
    <div
      className={cn(
        boardColumns.length > 4
          ? 'flex h-full gap-3 p-4 overflow-x-auto'
          : 'grid h-full grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3 p-4',
      )}
      data-testid="kanban-unified"
    >
      {boardColumns.map((col) =>
        renderColumn(
          col,
          cards.filter((c) => cardMatchesColumn(c, col)),
          undefined,
          false,
        ),
      )}
    </div>
  );
}
