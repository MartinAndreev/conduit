import { useEffect, useMemo, useState } from 'react';
import {
  ArrowRight,
  Columns3,
  ExternalLink,
  FileCode2,
  Filter,
  FolderKanban,
  GitBranch,
  Globe,
  Layers,
  LayoutList,
  Plug,
  Plus,
  RefreshCw,
  Rows3,
  Search,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { DataTable, createDataTableColumnHelper, type DataTableColumnDef } from '@/shared/ui/data-table';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { cn } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  BotGroupDTO,
  CatalogEntryDTO,
  EffectiveBotProfile,
  ExternalTaskItem,
  TaskProvider,
  TaskStatusKind,
} from '@/shared/api/types';
import { useKanbanBoard, usePMProviders } from '../api/queries';
import { useKanbanMutations } from '../api/commands';
import {
  externalTaskToBoardCard,
  type CreateKanbanCardInput,
  type KanbanBoardCardDTO,
  type KanbanProjectSummaryDTO,
  type KanbanStatus,
  type UpdateKanbanCardInput,
} from '../api/types';
import { useTasksHub, type KanbanGroupingMode } from '../hooks/useTasksHub';
import { KanbanBoardCanvas } from './KanbanBoardCanvas';
import { KanbanCardModal } from './KanbanCardModal';
import { StoryViewerDrawer } from './StoryViewerDrawer';

export interface TasksIntegrationsViewProps {
  transport?: DaemonTransport | null;
  projects?: CatalogEntryDTO[];
  bots?: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  activeProjectId?: string;
  tasks?: ExternalTaskItem[];
  initialProvider?: TaskProvider;
  initialViewMode?: 'list' | 'board';
  initialGrouping?: KanbanGroupingMode;
  initialScopeProjectId?: string;
  onOpenTaskWorkspace?: (task: ExternalTaskItem) => void;
  onNavigateToThread?: (projectId: string, threadId: string) => void;
  onOpenIntegrations?: () => void;
  onCreateTask?: (provider: TaskProvider) => void;
  onRefresh?: () => void;
}

const PROVIDERS: Array<{ id: TaskProvider; label: string; sectionTitle: string }> = [
  { id: 'local', label: 'All / Local', sectionTitle: 'ALL WORKSPACE TASKS' },
  { id: 'linear', label: 'Linear', sectionTitle: 'LINEAR ISSUES' },
  { id: 'speckit', label: 'Spec Kit', sectionTitle: 'GITHUB SPEC KIT SPECS' },
  { id: 'jira', label: 'Jira', sectionTitle: 'JIRA ISSUES' },
  { id: 'clickup', label: 'ClickUp', sectionTitle: 'CLICKUP TASKS' },
  { id: 'github', label: 'GitHub', sectionTitle: 'GITHUB ISSUES & PRS' },
];

const STATUS_STYLE: Record<TaskStatusKind, { pill: string; dot: string; colTitle: string }> = {
  backlog: {
    pill: 'bg-slate-500/12 text-slate-300 border-slate-500/30',
    dot: 'bg-slate-400',
    colTitle: 'Backlog',
  },
  in_progress: {
    pill: 'bg-amber-500/15 text-amber-200 border-amber-500/35',
    dot: 'bg-amber-400',
    colTitle: 'In Progress',
  },
  in_review: {
    pill: 'bg-sky-500/15 text-sky-200 border-sky-500/35',
    dot: 'bg-sky-400',
    colTitle: 'In Review',
  },
  done: {
    pill: 'bg-violet-500/15 text-violet-200 border-violet-500/35',
    dot: 'bg-violet-400',
    colTitle: 'Done',
  },
};

const cardColumnHelper = createDataTableColumnHelper<KanbanBoardCardDTO>();

function ProviderGlyph({ provider, className }: { provider: TaskProvider; className?: string }) {
  if (provider === 'github') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M12 2C6.48 2 2 6.58 2 12.26c0 4.53 2.87 8.38 6.84 9.74.5.1.68-.22.68-.48 0-.24-.01-.87-.01-1.7-2.78.62-3.37-1.37-3.37-1.37-.45-1.18-1.11-1.5-1.11-1.5-.91-.64.07-.63.07-.63 1 .07 1.53 1.05 1.53 1.05.89 1.57 2.34 1.12 2.91.85.09-.66.35-1.12.63-1.37-2.22-.26-4.55-1.14-4.55-5.08 0-1.12.39-2.04 1.03-2.76-.1-.26-.45-1.3.1-2.71 0 0 .84-.28 2.75 1.05A9.38 9.38 0 0 1 12 6.84c.85 0 1.71.12 2.51.35 1.91-1.33 2.75-1.05 2.75-1.05.55 1.41.2 2.45.1 2.71.64.72 1.03 1.64 1.03 2.76 0 3.95-2.34 4.82-4.57 5.07.36.32.68.94.68 1.9 0 1.37-.01 2.48-.01 2.82 0 .27.18.59.69.48A10.02 10.02 0 0 0 22 12.26C22 6.58 17.52 2 12 2Z" />
      </svg>
    );
  }
  if (provider === 'linear') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M3.15 13.73a9.5 9.5 0 0 0 7.12 7.12l-7.12-7.12Zm-.62-2.76 10.5 10.5a9.6 9.6 0 0 0 1.88-.45L2.98 9.09a9.6 9.6 0 0 0-.45 1.88Zm1.2-3.44 12.74 12.74a9.6 9.6 0 0 0 1.37-.96L4.69 6.16a9.6 9.6 0 0 0-.96 1.37Zm2.22-2.55 13.07 13.07A9.5 9.5 0 1 0 5.95 4.98Z" />
      </svg>
    );
  }
  if (provider === 'jira') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M11.53 2c0 2.4 1.97 4.35 4.35 4.35h1.78v1.7c0 2.4 1.94 4.34 4.34 4.35V2.84a.84.84 0 0 0-.84-.84h-9.63ZM6.77 6.8a4.36 4.36 0 0 0 4.34 4.34h1.8v1.72a4.36 4.36 0 0 0 4.34 4.34V7.63a.84.84 0 0 0-.83-.83H6.77ZM2 11.6c0 2.4 1.95 4.34 4.35 4.35h1.78v1.71c0 2.4 1.94 4.34 4.35 4.34v-9.57a.84.84 0 0 0-.84-.83H2Z" />
      </svg>
    );
  }
  if (provider === 'speckit') {
    return <FileCode2 className={className} />;
  }
  if (provider === 'clickup') {
    return (
      <svg viewBox="0 0 24 24" className={className} fill="currentColor">
        <path d="M5.2 15.8c1.7 2.2 4.1 3.4 6.8 3.4 2.7 0 5.1-1.2 6.8-3.4l2.4 1.9C19 20.6 15.7 22.2 12 22.2s-7-1.6-9.2-4.5l2.4-1.9ZM12 2l8.5 7.2-2 2.3L12 6l-6.5 5.5-2-2.3L12 2Z" />
      </svg>
    );
  }
  return <Columns3 className={className} />;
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

export function TasksIntegrationsView({
  transport = null,
  projects: catalogProjects = [],
  bots = [],
  groups = [],
  activeProjectId,
  tasks = [],
  initialProvider = 'linear',
  initialViewMode = 'list',
  initialGrouping = 'unified',
  initialScopeProjectId = 'all',
  onOpenTaskWorkspace,
  onNavigateToThread,
  onOpenIntegrations,
  onCreateTask,
  onRefresh,
}: TasksIntegrationsViewProps) {
  const isLive = Boolean(transport);
  const boardQuery = useKanbanBoard(transport, 'all');
  const pmProvidersQuery = usePMProviders(transport);
  const mutations = useKanbanMutations(transport);

  const [modalOpen, setModalOpen] = useState(false);
  const [modalMode, setModalMode] = useState<'create' | 'edit'>('create');
  const [editingCard, setEditingCard] = useState<KanbanBoardCardDTO | null>(null);
  const [viewingCard, setViewingCard] = useState<KanbanBoardCardDTO | null>(null);
  const [modalDefaultProjectId, setModalDefaultProjectId] = useState<string | undefined>(undefined);
  const [modalDefaultStatus, setModalDefaultStatus] = useState<KanbanStatus>('backlog');
  const [actionError, setActionError] = useState<string | null>(null);
  const [openingCardId, setOpeningCardId] = useState<string | null>(null);

  const fallbackCards = useMemo(
    () => tasks.map((item, idx) => externalTaskToBoardCard(item, idx)),
    [tasks],
  );

  const allCards = useMemo<KanbanBoardCardDTO[]>(() => {
    if (isLive) {
      return boardQuery.data?.cards ?? [];
    }
    return fallbackCards;
  }, [isLive, boardQuery.data, fallbackCards]);

  const boardProjects = useMemo<KanbanProjectSummaryDTO[]>(() => {
    if (isLive) {
      const fromBoard = boardQuery.data?.projects ?? [];
      if (fromBoard.length > 0) return fromBoard;
      return catalogProjects.map((entry) => ({
        id: entry.project.id,
        name: entry.project.name,
        card_count: 0,
      }));
    }
    const seen = new Map<string, KanbanProjectSummaryDTO>();
    for (const c of fallbackCards) {
      const existing = seen.get(c.project_id);
      if (existing) {
        existing.card_count += 1;
      } else {
        seen.set(c.project_id, { id: c.project_id, name: c.project_name, card_count: 1 });
      }
    }
    return Array.from(seen.values());
  }, [isLive, boardQuery.data, catalogProjects, fallbackCards]);

  const { state, dispatch, filteredCards, swimlanes } = useTasksHub(
    allCards,
    boardProjects,
    initialProvider,
    initialViewMode,
    initialScopeProjectId,
    initialGrouping,
  );
  const { provider, subTab, viewMode, grouping, scopeProjectId, statusFilter, search, collapsedLanes } = state;

  const providerStatuses = boardQuery.data?.providers ?? [];
  const pmProviders = pmProvidersQuery.data ?? [];

  // Only expose external sources that are actually configured/healthy or have synced cards.
  const visibleProviders = useMemo(() => {
    const activeSet = new Set<TaskProvider>(['local']);
    for (const st of pmProviders) {
      if (st.enabled && st.healthy) {
        activeSet.add(st.provider as TaskProvider);
      }
    }
    for (const st of providerStatuses) {
      if (st.healthy || st.count > 0) {
        activeSet.add(st.provider as TaskProvider);
      }
    }
    for (const c of allCards) {
      const p = (c.external_provider || c.source) as TaskProvider;
      if (p) activeSet.add(p);
    }
    return PROVIDERS.filter((p) => activeSet.has(p.id));
  }, [pmProviders, providerStatuses, allCards]);

  const unconfiguredCount = PROVIDERS.length - visibleProviders.length;

  useEffect(() => {
    if (visibleProviders.length > 0 && !visibleProviders.some((p) => p.id === provider)) {
      dispatch({ type: 'set_provider', provider: 'local' });
    }
  }, [visibleProviders, provider, dispatch]);

  const activeProviderMeta = PROVIDERS.find((p) => p.id === provider) ?? PROVIDERS[0];
  const activePMProviderStatus = pmProviders.find((p) => p.provider === provider);
  const resolvedViewingCard = useMemo(() => {
    if (!viewingCard) return null;
    return allCards.find((c) => c.id === viewingCard.id && c.project_id === viewingCard.project_id) ?? viewingCard;
  }, [allCards, viewingCard]);

  const handleRefresh = () => {
    if (isLive) {
      void boardQuery.refetch();
      void pmProvidersQuery.refetch();
    }
    onRefresh?.();
  };

  const handleOpenCreateModal = (projectId?: string, status: KanbanStatus = 'backlog') => {
    if (!isLive) {
      onCreateTask?.(provider);
      return;
    }
    setActionError(null);
    setModalMode('create');
    setEditingCard(null);
    setModalDefaultProjectId(
      projectId ?? (scopeProjectId !== 'all' ? scopeProjectId : activeProjectId ?? boardProjects[0]?.id),
    );
    setModalDefaultStatus(status);
    setModalOpen(true);
  };

  const handleOpenEditModal = (card: KanbanBoardCardDTO) => {
    if (!isLive || card.read_only) return;
    setActionError(null);
    setModalMode('edit');
    setEditingCard(card);
    setModalOpen(true);
  };

  const handleCreateCard = async (input: CreateKanbanCardInput) => {
    setActionError(null);
    try {
      await mutations.createCard.mutateAsync(input);
      setModalOpen(false);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleUpdateCard = async (input: UpdateKanbanCardInput) => {
    setActionError(null);
    try {
      await mutations.updateCard.mutateAsync(input);
      setModalOpen(false);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleDeleteCard = async (projectId: string, cardId: string) => {
    setActionError(null);
    try {
      await mutations.deleteCard.mutateAsync({ projectId, cardId });
      setModalOpen(false);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleMoveCard = (
    card: KanbanBoardCardDTO,
    targetStatus: KanbanStatus,
    targetNativeStatus?: string,
  ) => {
    if (!isLive) return;
    setActionError(null);
    const isExternal = card.source !== 'local' || Boolean(card.external_provider);
    if (isExternal && transport) {
      const targetProvider = card.external_provider || card.source;
      const storyId = card.external_id || card.key;
      const nextStatus = targetNativeStatus || targetStatus;
      void transport
        .request('POST', '/api/v1/pm/story/transition', {
          project_id: card.project_id || undefined,
          provider: targetProvider,
          story_id: storyId,
          status: nextStatus,
        })
        .then(() => {
          void boardQuery.refetch();
        })
        .catch((err) => {
          setActionError(err instanceof Error ? err.message : String(err));
        });
      return;
    }
    mutations.moveCard.mutate(
      {
        projectId: card.project_id,
        cardId: card.id,
        status: targetStatus,
        position: Date.now() % 1_000_000,
        expected_version: card.version ?? 0,
      },
      {
        onError: (err) => {
          setActionError(err instanceof Error ? err.message : String(err));
        },
      },
    );
  };

  const handleOpenCardThread = async (card: KanbanBoardCardDTO) => {
    if (!isLive) {
      const legacy = tasks.find((t) => t.id === card.id);
      if (legacy) onOpenTaskWorkspace?.(legacy);
      return;
    }
    const targetProjectId =
      card.project_id ||
      (scopeProjectId !== 'all' ? scopeProjectId : boardProjects[0]?.id || catalogProjects[0]?.project.id || '');
    if (card.linked_thread) {
      onNavigateToThread?.(targetProjectId, card.linked_thread.id);
      return;
    }
    if (!targetProjectId) {
      setActionError('Add a local project or configure Project Settings -> PM Mapping before opening a thread.');
      return;
    }
    setActionError(null);
    setOpeningCardId(card.id);
    try {
      const res = await mutations.openThread.mutateAsync({
        projectId: targetProjectId,
        cardId: card.id,
        title: card.title,
        external_provider: card.external_provider || (card.source !== 'local' ? card.source : undefined),
        external_id: card.external_id || (card.source !== 'local' ? card.key : undefined),
      });
      if (res.thread?.id) {
        onNavigateToThread?.(targetProjectId, res.thread.id);
      }
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    } finally {
      setOpeningCardId(null);
    }
  };

  const columns = useMemo<ReadonlyArray<DataTableColumnDef<KanbanBoardCardDTO>>>(
    () =>
      cardColumnHelper.columns([
        cardColumnHelper.accessor('key', {
          header: 'Key',
          cell: (info) => (
            <span className="font-mono text-[11.5px] text-muted-foreground whitespace-nowrap">
              {info.getValue()}
            </span>
          ),
        }),
        cardColumnHelper.accessor('title', {
          header: 'Issue',
          cell: (info) => {
            const item = info.row.original;
            return (
              <div className="flex items-center gap-2 min-w-0">
                <PriorityBars priority={item.priority} />
                <span className="truncate font-medium text-foreground/95">{item.title}</span>
                {scopeProjectId === 'all' && (
                  <Badge variant="secondary" className="hidden lg:inline-flex shrink-0 text-[9.5px]">
                    {item.project_name}
                  </Badge>
                )}
                {item.linked_thread?.base_branch && (
                  <Badge variant="outline" className="hidden xl:inline-flex shrink-0 font-mono text-[9.5px]">
                    <GitBranch className="h-2.5 w-2.5 text-sky-400" />
                    {item.linked_thread.base_branch.replace(/^feature\//, '')}
                  </Badge>
                )}
              </div>
            );
          },
        }),
        cardColumnHelper.accessor((row) => row.labels ?? [], {
          id: 'labels',
          header: 'Labels',
          enableSorting: false,
          cell: (info) => (
            <div className="flex flex-wrap gap-1">
              {(info.getValue() as string[]).map((lbl: string) => (
                <Badge key={lbl} variant="secondary" className="text-[10px]">
                  {lbl}
                </Badge>
              ))}
            </div>
          ),
        }),
        cardColumnHelper.accessor((row) => row.status_label || STATUS_STYLE[row.status].colTitle, {
          id: 'statusLabel',
          header: 'Status',
          cell: (info) => {
            const item = info.row.original;
            const st = STATUS_STYLE[item.status] ?? STATUS_STYLE.backlog;
            return (
              <span
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10.5px] font-medium whitespace-nowrap',
                  st.pill,
                )}
              >
                <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                {info.getValue()}
              </span>
            );
          },
        }),
        cardColumnHelper.display({
          id: 'progress',
          header: 'Progress',
          cell: (info) => {
            const item = info.row.original;
            return (
              <div className="flex items-center gap-1.5 text-[10.5px] text-muted-foreground whitespace-nowrap">
                {item.todo_progress ? (
                  <span className="font-mono text-emerald-400">
                    {item.todo_progress.done}/{item.todo_progress.total} TODOs
                  </span>
                ) : (
                  <span>—</span>
                )}
                {item.pr && (
                  <Badge variant="outline" className="font-mono text-[9.5px]">
                    {item.pr.number ? `#${item.pr.number}` : 'PR'} · {item.pr.ci_status || item.pr.state}
                  </Badge>
                )}
              </div>
            );
          },
        }),
        cardColumnHelper.display({
          id: 'workspace',
          header: 'Workspace',
          cell: (info) => {
            const item = info.row.original;
            return (
              <div className="inline-flex items-center gap-1 whitespace-nowrap">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      size="icon-sm"
                      variant={item.linked_thread ? 'secondary' : 'ghost'}
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleOpenCardThread(item);
                      }}
                      aria-label={
                        item.linked_thread ? `Open thread for ${item.key}` : `Start thread for ${item.key}`
                      }
                    >
                      <ArrowRight className="h-3.5 w-3.5" />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent side="left">
                    {item.linked_thread ? 'Open linked Task Thread' : 'Create Task Thread + Worktree'}
                  </TooltipContent>
                </Tooltip>
                {item.external_url && (
                  <a
                    href={item.external_url}
                    target="_blank"
                    rel="noreferrer"
                    onClick={(e) => e.stopPropagation()}
                    className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
                    aria-label={`Open ${item.key} externally`}
                  >
                    <ExternalLink className="h-3.5 w-3.5" />
                  </a>
                )}
              </div>
            );
          },
        }),
      ]),
    [scopeProjectId, isLive, tasks],
  );

  return (
    <div className="flex h-full flex-col bg-background text-foreground select-none overflow-hidden">
      {/* Top Bar */}
      <header className="flex min-h-11 shrink-0 flex-wrap items-center justify-between gap-2 border-b border-border bg-panel/70 px-3 py-1.5 sm:flex-nowrap sm:gap-3 sm:px-4">
        <div className="flex flex-wrap items-center gap-2 min-w-0 sm:flex-nowrap sm:gap-2.5">
          <h1 className="text-xs font-semibold tracking-tight text-foreground">Tasks</h1>

          {/* Global vs Per-Project Scope Selector */}
          <Select
            value={scopeProjectId}
            onValueChange={(projectId) => dispatch({ type: 'set_scope_project', projectId })}
          >
            <SelectTrigger size="sm" aria-label="Project scope" className="w-[136px] sm:w-[168px]">
              <span className="inline-flex items-center gap-1.5 truncate">
                {scopeProjectId === 'all' ? (
                  <Globe className="h-3 w-3 text-primary shrink-0" />
                ) : (
                  <FolderKanban className="h-3 w-3 text-primary shrink-0" />
                )}
                <SelectValue />
              </span>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All Projects (Global)</SelectItem>
              {boardProjects.map((proj) => (
                <SelectItem key={proj.id} value={proj.id}>
                  {proj.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          {/* Configured Provider Tabs */}
          <div
            role="tablist"
            aria-label="Issue provider"
            className="inline-flex items-center gap-0.5 rounded-md border border-border bg-background/80 p-0.5"
          >
            {visibleProviders.map((p) => {
              const active = provider === p.id;
              return (
                <Tooltip key={p.id}>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      role="tab"
                      aria-selected={active}
                      aria-label={p.label}
                      onClick={() => dispatch({ type: 'set_provider', provider: p.id })}
                      className={cn(
                        'inline-flex h-6 items-center gap-1.5 rounded px-2 text-[11px] font-medium transition-colors cursor-pointer',
                        active
                          ? 'bg-accent text-foreground shadow-xs'
                          : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <ProviderGlyph
                        provider={p.id}
                        className={cn(
                          'h-3.5 w-3.5',
                          active && p.id === 'linear' && 'text-violet-300',
                          active && p.id === 'speckit' && 'text-emerald-300',
                          active && p.id === 'jira' && 'text-sky-400',
                          active && p.id === 'clickup' && 'text-fuchsia-300',
                          active && p.id === 'github' && 'text-foreground',
                          active && p.id === 'local' && 'text-emerald-400',
                        )}
                      />
                      <span className="hidden md:inline">{p.label}</span>
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{p.label}</TooltipContent>
                </Tooltip>
              );
            })}
          </div>

          {unconfiguredCount > 0 && onOpenIntegrations && (
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  onClick={onOpenIntegrations}
                  aria-label="Add integration source"
                  className="inline-flex h-7 items-center gap-1 rounded-md border border-dashed border-border/80 bg-background/40 px-2 text-[11px] font-medium text-muted-foreground hover:border-primary/50 hover:bg-accent/50 hover:text-foreground transition-colors cursor-pointer shrink-0"
                >
                  <Plug className="h-3 w-3" />
                  <span className="hidden sm:inline">Add source</span>
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom">
                Connect Linear, Jira, ClickUp, GitHub, or Spec Kit in Settings → Integrations
              </TooltipContent>
            </Tooltip>
          )}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          <Button
            size="icon-sm"
            variant="ghost"
            onClick={handleRefresh}
            title="Sync board & providers"
            aria-label="Sync issues"
          >
            <RefreshCw className={cn('h-3.5 w-3.5', boardQuery.isFetching && 'animate-spin')} />
          </Button>
          <Button
            size="sm"
            onClick={() => handleOpenCreateModal()}
            disabled={isLive && boardProjects.length === 0}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>New</span>
          </Button>
        </div>
      </header>

      {/* Secondary Nav + Filters + Search */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/80 bg-panel/35 px-3 sm:flex-nowrap sm:gap-3 sm:px-4">
        <div className="flex items-center gap-4 text-xs">
          {(
            [
              { id: 'issues', label: 'All Cards' },
              { id: 'has_workspace', label: 'Has Thread' },
            ] as const
          ).map((tab) => {
            const active = subTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => dispatch({ type: 'set_sub_tab', subTab: tab.id })}
                className={cn(
                  'relative py-2.5 text-[11.5px] font-medium transition-colors cursor-pointer',
                  active
                    ? 'text-foreground after:absolute after:bottom-0 after:left-0 after:right-0 after:h-[2px] after:bg-primary'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {tab.label}
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2 py-1.5 sm:flex-nowrap">
          <Select
            value={statusFilter}
            onValueChange={(v) => dispatch({ type: 'set_status_filter', status: v as TaskStatusKind | 'all' })}
          >
            <SelectTrigger size="sm" aria-label="Status filter" className="w-[122px] sm:w-[134px]">
              <span className="inline-flex items-center gap-1.5">
                <Filter className="h-3 w-3 text-muted-foreground shrink-0" />
                <SelectValue />
              </span>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All statuses</SelectItem>
              <SelectItem value="backlog">Backlog</SelectItem>
              <SelectItem value="in_progress">In Progress</SelectItem>
              <SelectItem value="in_review">In Review</SelectItem>
              <SelectItem value="done">Done</SelectItem>
            </SelectContent>
          </Select>

          <div className="relative min-w-[130px] flex-1 sm:w-52 sm:flex-none">
            <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
              placeholder="Search cards..."
              className="h-7 pl-7 pr-9 text-[11.5px] bg-background/80"
            />
            <span className="pointer-events-none absolute right-2 top-1.5 font-mono text-[9.5px] text-muted-foreground/60">
              ⌘F
            </span>
          </div>
        </div>
      </div>

      {/* Section Subheader + Unified / Grouped Swimlanes Toggle + List/Board Toggle */}
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2 border-b border-border/60 bg-background">
        <div className="flex items-center gap-2 text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
          <ProviderGlyph provider={provider} className="h-3.5 w-3.5 text-muted-foreground" />
          <span>{activeProviderMeta.sectionTitle}</span>
          {providerStatuses.map((ps) => (
            <Badge
              key={ps.plugin_id}
              variant={ps.healthy ? 'secondary' : 'destructive'}
              className="text-[9.5px] normal-case"
              title={ps.error || `${ps.provider}: ${ps.count} stories synced`}
            >
              {ps.provider}: {ps.healthy ? `${ps.count} synced` : 'sync error'}
            </Badge>
          ))}
          {activePMProviderStatus?.rate_limit?.daily_limit ? (
            <Badge
              variant={activePMProviderStatus.rate_limit.cooldown_until ? 'destructive' : 'outline'}
              className="text-[9.5px] font-mono normal-case"
            >
              {activePMProviderStatus.provider}: {activePMProviderStatus.rate_limit.daily_used ?? 0}/
              {activePMProviderStatus.rate_limit.daily_limit} daily
            </Badge>
          ) : null}
        </div>

        <div className="flex items-center gap-2">
          {/* Unified vs Grouped by Project (Swimlanes) Toggle */}
          {viewMode === 'board' && scopeProjectId === 'all' && (
            <div
              role="group"
              aria-label="Kanban grouping mode"
              className="inline-flex rounded-md border border-border bg-panel/70 p-0.5"
            >
              <button
                type="button"
                aria-pressed={grouping === 'unified'}
                onClick={() => dispatch({ type: 'set_grouping', grouping: 'unified' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium cursor-pointer transition-colors',
                  grouping === 'unified'
                    ? 'bg-accent text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <Layers className="h-3 w-3" />
                <span>Unified</span>
              </button>
              <button
                type="button"
                aria-pressed={grouping === 'project'}
                onClick={() => dispatch({ type: 'set_grouping', grouping: 'project' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium cursor-pointer transition-colors',
                  grouping === 'project'
                    ? 'bg-accent text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <Rows3 className="h-3 w-3" />
                <span>By Project</span>
              </button>
            </div>
          )}

          {/* List / Board Toggle */}
          <div className="inline-flex rounded-md border border-border bg-panel/70 p-0.5">
            <button
              type="button"
              onClick={() => dispatch({ type: 'set_view_mode', viewMode: 'list' })}
              aria-label="List view"
              className={cn(
                'rounded p-1 cursor-pointer transition-colors',
                viewMode === 'list' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <LayoutList className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => dispatch({ type: 'set_view_mode', viewMode: 'board' })}
              aria-label="Kanban board view"
              className={cn(
                'rounded p-1 cursor-pointer transition-colors',
                viewMode === 'board' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              <Columns3 className="h-3.5 w-3.5" />
            </button>
          </div>

          <span className="text-[11px] font-mono text-muted-foreground">{filteredCards.length} shown</span>
        </div>
      </div>

      {/* Inline Error Banner */}
      {(actionError || boardQuery.error) && (
        <div className="flex items-center justify-between border-b border-destructive/30 bg-destructive/10 px-4 py-1.5 text-xs text-destructive">
          <span>
            {actionError || (boardQuery.error instanceof Error ? boardQuery.error.message : 'Failed to load Kanban board')}
          </span>
          {actionError && (
            <button
              type="button"
              onClick={() => setActionError(null)}
              className="text-[11px] underline cursor-pointer"
            >
              Dismiss
            </button>
          )}
        </div>
      )}

      {/* Body: TanStack DataTable OR Kanban Board (Unified / Project Swimlanes) */}
      <div className="flex-1 overflow-auto">
        {viewMode === 'list' ? (
          <DataTable
            data={filteredCards}
            columns={columns}
            onRowClick={(row) => setViewingCard(row)}
            emptyMessage={
              isLive && allCards.length === 0
                ? 'No Kanban cards yet. Click "+ New" to create your first card.'
                : 'No issues match the current filter.'
            }
          />
        ) : (
          <KanbanBoardCanvas
            cards={filteredCards}
            swimlanes={swimlanes}
            bots={bots}
            groups={groups}
            grouping={scopeProjectId === 'all' ? grouping : 'unified'}
            isGlobalScope={scopeProjectId === 'all'}
            useNativeColumns={provider === 'linear' || provider === 'jira' || provider === 'clickup'}
            collapsedLanes={collapsedLanes}
            canMutate={isLive}
            openingCardId={openingCardId}
            onToggleLane={(projectId) => dispatch({ type: 'toggle_lane', projectId })}
            onMoveCard={handleMoveCard}
            onEditCard={handleOpenEditModal}
            onViewStory={(card) => setViewingCard(card)}
            onOpenCardThread={(card) => void handleOpenCardThread(card)}
            onQuickCreateCard={handleOpenCreateModal}
          />
        )}
      </div>

      {/* Unified Story Viewer + Inline Comments Drawer (CON-18) */}
      <StoryViewerDrawer
        open={Boolean(resolvedViewingCard)}
        card={resolvedViewingCard}
        transport={transport}
        openingThread={Boolean(resolvedViewingCard && openingCardId === resolvedViewingCard.id)}
        onClose={() => setViewingCard(null)}
        onOpenThread={(card) => void handleOpenCardThread(card)}
        onEditLocalCard={(card) => {
          setViewingCard(null);
          handleOpenEditModal(card);
        }}
        onTransitionLocalCard={handleMoveCard}
      />

      {/* Create / Edit Local Kanban Card Modal */}
      <KanbanCardModal
        open={modalOpen}
        mode={modalMode}
        card={editingCard}
        projects={boardProjects}
        bots={bots}
        groups={groups}
        defaultProjectId={modalDefaultProjectId}
        defaultStatus={modalDefaultStatus}
        submitting={mutations.createCard.isPending || mutations.updateCard.isPending}
        deleting={mutations.deleteCard.isPending}
        error={actionError}
        onClose={() => setModalOpen(false)}
        onCreate={handleCreateCard}
        onUpdate={handleUpdateCard}
        onDelete={handleDeleteCard}
      />
    </div>
  );
}
