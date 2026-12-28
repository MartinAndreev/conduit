import { useState } from 'react';
import {
  Archive,
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  Cpu,
  FolderGit2,
  GitBranch,
  GitPullRequest,
  Hash,
  MessageSquare,
  Plus,
  Search,
  Settings,
  Users,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { useSidebarState } from '@/features/workbench';
import { cn } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import {
  GLOBAL_GROUP_PROJECT_ID,
  isBotEnabledForProject,
  type CatalogEntryDTO,
  type EffectiveBotProfile,
  type HarnessQuotaViewDTO,
  type Locale,
  type PullRequestDTO,
  type ThreadDTO,
  type WorktreeViewDTO,
} from '@/shared/api/types';

export interface SidebarProps {
  projects: CatalogEntryDTO[];
  threadsByProject: Record<string, ThreadDTO[]>;
  worktreesByProject: Record<string, WorktreeViewDTO[]>;
  prsByProject: Record<string, PullRequestDTO[]>;
  bots: EffectiveBotProfile[];
  botUnreadCounts?: Record<string, number>;
  botLastSnippet?: Record<string, string>;
  botWorkingIds?: Record<string, boolean>;
  threadUnreadCounts?: Record<string, number>;
  threadWorkingKeys?: Record<string, boolean>;
  activeSelection:
    | { kind: 'thread'; projectId: string; threadId: string; worktreeId?: string }
    | { kind: 'bot'; botId: string }
    | { kind: 'bots_directory' };
  onSelectThread: (projectId: string, threadId: string, worktreeId?: string) => void;
  onSelectBot: (botId: string) => void;
  onCreateProject?: () => void;
  onOpenProjectSettings?: (projectId: string) => void;
  onCreateThread?: (projectId: string) => void;
  onArchiveThread?: (projectId: string, threadId: string) => void | Promise<unknown>;
  onCreateGroupChat?: () => void;
  onToggleBotInProject?: (bot: EffectiveBotProfile, projectId: string, include: boolean) => void | Promise<unknown>;
  onManageBots?: () => void;
  quota: HarnessQuotaViewDTO | null;
  quotaWindow: 'day' | 'month';
  onChangeQuotaWindow: (window: 'day' | 'month') => void;
  onRefreshQuota?: () => void;
  locale: Locale;
  className?: string;
}

const BOT_ACCENTS: Record<string, string> = {
  assistant: 'bg-violet-500/20 text-violet-200',
  backend: 'bg-sky-500/20 text-sky-200',
  frontend: 'bg-fuchsia-500/20 text-fuchsia-200',
  reviewer: 'bg-emerald-500/20 text-emerald-200',
};

export function Sidebar({
  projects,
  threadsByProject,
  worktreesByProject,
  prsByProject,
  bots,
  botUnreadCounts = {},
  botLastSnippet = {},
  botWorkingIds = {},
  threadUnreadCounts = {},
  threadWorkingKeys = {},
  activeSelection,
  onSelectThread,
  onSelectBot,
  onCreateProject,
  onOpenProjectSettings,
  onCreateThread,
  onArchiveThread,
  onCreateGroupChat,
  onToggleBotInProject,
  onManageBots,
  locale,
  className,
}: SidebarProps) {
  const [pendingArchive, setPendingArchive] = useState<{
    projectId: string;
    threadId: string;
    title: string;
  } | null>(null);
  const [archiving, setArchiving] = useState(false);
  const { state, dispatch, query: q, filteredBots, filteredGroupChats, filteredProjects } = useSidebarState(
    bots,
    projects,
    threadsByProject,
  );
  const { search, collapsedProjects, expandedProjectBots, botsExpanded, groupChatsExpanded } = state;

  return (
    <aside
      aria-label="Workspace Sidebar"
      className={cn(
        'flex h-full w-[264px] shrink-0 flex-col border-r border-border bg-sidebar select-none',
        className,
      )}
    >
      {/* Top Search */}
      <div className="p-2.5 pb-2 border-b border-border/70">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
          <Input
            value={search}
            onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
            placeholder={t(locale, 'sidebar.search')}
            className="h-7 pl-7 pr-2 text-xs bg-background/80 border-border/80"
          />
        </div>
      </div>

      {/* Scrollable Bots + Projects Tree */}
      <div className="flex-1 overflow-y-auto px-2 py-2 space-y-3">
        {/* BOTS SECTION */}
        <section>
          <div className="flex items-center justify-between px-1 mb-1">
            <button
              type="button"
              onClick={() => dispatch({ type: 'toggle_bots_expanded' })}
              className="flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground hover:text-foreground cursor-pointer"
            >
              {botsExpanded ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
              <span>{t(locale, 'sidebar.bots')}</span>
              <span className="ml-0.5 text-muted-foreground/60">{filteredBots.length}</span>
            </button>
            {onManageBots && (
              <button
                type="button"
                onClick={onManageBots}
                title={t(locale, 'sidebar.manageBots')}
                className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                aria-label={t(locale, 'sidebar.manageBots')}
              >
                <Plus className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          {botsExpanded && (
            <div className="space-y-0.5">
              {filteredBots.map((bot) => {
                const selected = activeSelection.kind === 'bot' && activeSelection.botId === bot.id;
                const unread = botUnreadCounts[bot.id] ?? 0;
                const working = Boolean(botWorkingIds[bot.id]);
                const snippet = working
                  ? 'Thinking…'
                  : botLastSnippet[bot.id] ?? bot.description ?? bot.handle;
                return (
                  <button
                    key={bot.id}
                    type="button"
                    onClick={() => onSelectBot(bot.id)}
                    className={cn(
                      'w-full flex items-center gap-2 rounded-md px-1.5 py-1.5 text-left transition-colors cursor-pointer group',
                      selected
                        ? 'bg-accent text-foreground'
                        : unread > 0
                          ? 'bg-primary/10 text-foreground hover:bg-primary/15'
                          : 'text-foreground/85 hover:bg-accent/50',
                    )}
                  >
                    <Avatar
                      label={bot.avatar || bot.name}
                      src={bot.avatar_image || undefined}
                      accent={BOT_ACCENTS[bot.id]}
                      size="sm"
                      status={bot.enabled ? 'online' : 'idle'}
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center justify-between gap-1">
                        <span
                          className={cn(
                            'truncate text-xs leading-tight',
                            unread > 0 ? 'font-semibold text-foreground' : 'font-medium',
                          )}
                        >
                          {bot.name}
                        </span>
                        {working ? (
                          <span
                            className="inline-flex h-2 w-2 shrink-0 rounded-full bg-violet-400 animate-pulse"
                            title="Working..."
                          />
                        ) : (
                          bot.mapping?.harness && (
                            <span className="shrink-0 font-mono text-[9px] text-muted-foreground/80">
                              {bot.mapping.harness}
                            </span>
                          )
                        )}
                      </div>
                      <p
                        className={cn(
                          'truncate text-[11px] leading-tight mt-0.5',
                          working
                            ? 'text-violet-300'
                            : unread > 0
                              ? 'text-foreground/90 font-medium'
                              : 'text-muted-foreground',
                        )}
                      >
                        {snippet}
                      </p>
                    </div>
                    {unread > 0 && (
                      <span
                        aria-label={`${unread} unread`}
                        className="flex h-4 min-w-[16px] shrink-0 items-center justify-center rounded-full bg-primary px-1 text-[9.5px] font-semibold text-primary-foreground"
                      >
                        {unread}
                      </span>
                    )}
                  </button>
                );
              })}
              {onManageBots && (
                <button
                  type="button"
                  onClick={onManageBots}
                  className={cn(
                    'w-full flex items-center justify-between rounded-md px-2 py-1 text-[11px] transition-colors cursor-pointer',
                    activeSelection.kind === 'bots_directory'
                      ? 'bg-accent text-foreground font-medium'
                      : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                  )}
                >
                  <span>All bots &amp; defaults...</span>
                  <span className="font-mono text-[10px]">
                    {bots.filter((b) => b.enabled).length}/{bots.length}
                  </span>
                </button>
              )}
            </div>
          )}
        </section>

        {/* GROUP CHATS SECTION (Global multi-bot rooms) */}
        <section>
          <div className="flex items-center justify-between px-1 mb-1">
            <button
              type="button"
              onClick={() => dispatch({ type: 'toggle_group_chats_expanded' })}
              className="flex items-center gap-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground hover:text-foreground cursor-pointer"
            >
              {groupChatsExpanded ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
              <span>Group Chats</span>
              <span className="ml-0.5 text-muted-foreground/60">{filteredGroupChats.length}</span>
            </button>
            {onCreateGroupChat && (
              <button
                type="button"
                onClick={onCreateGroupChat}
                title="New Group Chat with selected bots"
                aria-label="New Group Chat"
                className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <Plus className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          {groupChatsExpanded && (
            <div className="space-y-0.5">
              {filteredGroupChats.length === 0 ? (
                onCreateGroupChat ? (
                  <button
                    type="button"
                    onClick={onCreateGroupChat}
                    className="w-full flex items-center gap-1.5 rounded-md border border-dashed border-border/70 px-2 py-1.5 text-[11px] text-muted-foreground hover:border-primary/40 hover:text-foreground transition-colors cursor-pointer"
                  >
                    <Users className="h-3 w-3 text-violet-400" />
                    <span>New multi-bot chat...</span>
                  </button>
                ) : (
                  <div className="px-2 py-1 text-[11px] text-muted-foreground/60">No group chats</div>
                )
              ) : (
                filteredGroupChats.map((room) => {
                  const isActive =
                    activeSelection.kind === 'thread' &&
                    activeSelection.projectId === GLOBAL_GROUP_PROJECT_ID &&
                    activeSelection.threadId === room.id;
                  const roomKey = `${GLOBAL_GROUP_PROJECT_ID}:${room.id}`;
                  const roomUnread = threadUnreadCounts[roomKey] ?? 0;
                  const roomWorking = Boolean(threadWorkingKeys[roomKey]);
                  return (
                    <button
                      key={room.id}
                      type="button"
                      onClick={() => onSelectThread(GLOBAL_GROUP_PROJECT_ID, room.id)}
                      className={cn(
                        'w-full flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                        isActive
                          ? 'bg-accent text-foreground ring-1 ring-primary/35'
                          : roomUnread > 0
                            ? 'bg-primary/10 text-foreground hover:bg-primary/15'
                            : 'text-foreground/85 hover:bg-accent/50',
                      )}
                    >
                      <Users className="h-3.5 w-3.5 shrink-0 text-violet-400" />
                      <span
                        className={cn(
                          'truncate text-xs flex-1',
                          roomUnread > 0 ? 'font-semibold text-foreground' : 'font-medium',
                        )}
                      >
                        {room.title}
                      </span>
                      {roomWorking && (
                        <span
                          className="h-2 w-2 shrink-0 rounded-full bg-violet-400 animate-pulse"
                          title="Bot working..."
                        />
                      )}
                      {roomUnread > 0 && (
                        <span
                          aria-label={`${roomUnread} unread`}
                          className="flex h-4 min-w-[16px] shrink-0 items-center justify-center rounded-full bg-primary px-1 text-[9.5px] font-semibold text-primary-foreground"
                        >
                          {roomUnread}
                        </span>
                      )}
                    </button>
                  );
                })
              )}
            </div>
          )}
        </section>

        {/* PROJECTS & NESTED THREADS / CHILD WORKTREES */}
        <section>
          <div className="flex items-center justify-between px-1 mb-1">
            <div className="flex items-center gap-1">
              <span className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                {t(locale, 'sidebar.projects')}
              </span>
              <span className="ml-0.5 text-[10px] text-muted-foreground/60">{filteredProjects.length}</span>
            </div>
            {onCreateProject && (
              <button
                type="button"
                onClick={onCreateProject}
                title={t(locale, 'sidebar.newProject')}
                aria-label={t(locale, 'sidebar.newProject')}
                className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <Plus className="h-3.5 w-3.5" />
              </button>
            )}
          </div>

          <div className="space-y-1.5">
            {filteredProjects.length === 0 && onCreateProject && !q && (
              <button
                type="button"
                onClick={onCreateProject}
                className="w-full flex items-center gap-1.5 rounded-md border border-dashed border-border/70 px-2 py-1.5 text-[11px] text-muted-foreground hover:border-primary/40 hover:text-foreground transition-colors cursor-pointer"
              >
                <FolderGit2 className="h-3 w-3 text-violet-400" />
                <span>{t(locale, 'sidebar.newProject')}...</span>
              </button>
            )}
            {filteredProjects.map((entry) => {
              const pid = entry.project.id;
              const isCollapsed = collapsedProjects[pid];
              const threads = (threadsByProject[pid] ?? []).filter(
                (th) =>
                  (th.status || '').toLowerCase() !== 'archived' &&
                  (!q || th.title.toLowerCase().includes(q) || entry.project.name.toLowerCase().includes(q)),
              );
              const allWts = worktreesByProject[pid] ?? [];
              const prs = prsByProject[pid] ?? [];

              return (
                <div key={pid} className="space-y-0.5">
                  <div className="flex items-center justify-between rounded-md px-1 py-1 hover:bg-accent/40 group">
                    <button
                      type="button"
                      onClick={() => dispatch({ type: 'toggle_project', projectId: pid })}
                      className="flex min-w-0 flex-1 items-center gap-1.5 text-left cursor-pointer"
                    >
                      {isCollapsed ? (
                        <ChevronRight className="h-3 w-3 shrink-0 text-muted-foreground" />
                      ) : (
                        <ChevronDown className="h-3 w-3 shrink-0 text-muted-foreground" />
                      )}
                      <FolderGit2 className="h-3.5 w-3.5 shrink-0 text-violet-400/90" />
                      <span className="truncate text-xs font-semibold text-foreground/95">
                        {entry.project.name}
                      </span>
                      <Badge variant="secondary" className="ml-auto text-[9px] px-1 py-0">
                        local
                      </Badge>
                    </button>
                    {onOpenProjectSettings && (
                      <button
                        type="button"
                        onClick={() => onOpenProjectSettings(pid)}
                        title={`Project settings for ${entry.project.name}`}
                        className="ml-1 rounded p-0.5 text-muted-foreground opacity-0 pointer-coarse:opacity-75 group-hover:opacity-100 focus:opacity-100 hover:bg-accent hover:text-foreground cursor-pointer transition-opacity"
                        aria-label={`Project settings ${entry.project.name}`}
                      >
                        <Settings className="h-3 w-3" />
                      </button>
                    )}
                    {onCreateThread && (
                      <button
                        type="button"
                        onClick={() => onCreateThread(pid)}
                        title={t(locale, 'sidebar.newThread')}
                        className="ml-1 rounded p-0.5 text-muted-foreground opacity-60 group-hover:opacity-100 hover:bg-accent hover:text-foreground cursor-pointer"
                        aria-label={`${t(locale, 'sidebar.newThread')} ${entry.project.name}`}
                      >
                        <Plus className="h-3 w-3" />
                      </button>
                    )}
                  </div>

                  {!isCollapsed && (
                    <div className="space-y-0.5 pl-2.5">
                      {threads.length === 0 ? (
                        <div className="px-2 py-1 text-[11px] text-muted-foreground/60">No threads</div>
                      ) : (
                        threads.map((th) => {
                          const threadWts = allWts.filter((w) => w.worktree.ThreadID === th.id);
                          const integrationWt = threadWts.find((w) => w.worktree.Role === 'integration');
                          const childWts = threadWts.filter((w) => w.worktree.Role === 'child');
                          const threadPR = prs.find((p) => p.ThreadID === th.id);
                          const isThreadActive =
                            activeSelection.kind === 'thread' &&
                            activeSelection.projectId === pid &&
                            activeSelection.threadId === th.id &&
                            (!activeSelection.worktreeId ||
                              activeSelection.worktreeId === integrationWt?.worktree.ID);

                          const threadKey = `${pid}:${th.id}`;
                          const threadUnread = threadUnreadCounts[threadKey] ?? 0;
                          const threadWorking = Boolean(threadWorkingKeys[threadKey]);

                          return (
                            <div key={th.id} className="space-y-0.5">
                              <button
                                type="button"
                                onClick={() => onSelectThread(pid, th.id, integrationWt?.worktree.ID)}
                                className={cn(
                                  'group w-full flex flex-col gap-0.5 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                                  isThreadActive
                                    ? 'bg-accent text-foreground ring-1 ring-primary/35'
                                    : threadUnread > 0
                                      ? 'bg-primary/10 text-foreground hover:bg-primary/15'
                                      : 'text-foreground/85 hover:bg-accent/50',
                                )}
                              >
                                <div className="flex items-center gap-1.5 min-w-0">
                                  {th.kind === 'task' ? (
                                    <Hash className="h-3 w-3 shrink-0 text-violet-400" />
                                  ) : (
                                    <MessageSquare className="h-3 w-3 shrink-0 text-muted-foreground" />
                                  )}
                                  <span
                                    className={cn(
                                      'truncate text-xs flex-1',
                                      threadUnread > 0 ? 'font-semibold text-foreground' : 'font-medium',
                                    )}
                                  >
                                    {th.title}
                                  </span>
                                  {onArchiveThread && (
                                    <span
                                      role="button"
                                      tabIndex={0}
                                      aria-label={`Archive ${th.title}`}
                                      title="Archive thread"
                                      onClick={(e) => {
                                        e.stopPropagation();
                                        setPendingArchive({ projectId: pid, threadId: th.id, title: th.title });
                                      }}
                                      onKeyDown={(e) => {
                                        if (e.key === 'Enter' || e.key === ' ') {
                                          e.preventDefault();
                                          e.stopPropagation();
                                          setPendingArchive({ projectId: pid, threadId: th.id, title: th.title });
                                        }
                                      }}
                                      className="hidden group-hover:inline-flex h-4 w-4 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-background/70 hover:text-amber-300"
                                    >
                                      <Archive className="h-3 w-3" />
                                    </span>
                                  )}
                                  {threadWorking && (
                                    <span
                                      className="h-2 w-2 shrink-0 rounded-full bg-violet-400 animate-pulse"
                                      title="Bot working..."
                                    />
                                  )}
                                  {threadUnread > 0 && (
                                    <span
                                      aria-label={`${threadUnread} unread`}
                                      className="flex h-4 min-w-[16px] shrink-0 items-center justify-center rounded-full bg-primary px-1 text-[9.5px] font-semibold text-primary-foreground"
                                    >
                                      {threadUnread}
                                    </span>
                                  )}
                                </div>
                                {(() => {
                                  const branchLabel = integrationWt?.worktree.BranchName || th.base_branch;
                                  const hasMeta = Boolean(
                                    branchLabel || th.linked_task_id || integrationWt?.worktree.Dirty || threadPR,
                                  );
                                  if (!hasMeta) return null;
                                  return (
                                    <div className="flex items-center gap-1.5 pl-4 text-[10px] text-muted-foreground min-w-0">
                                      {branchLabel ? (
                                        <span className="inline-flex items-center gap-1 min-w-0 text-muted-foreground/90">
                                          <GitBranch className="h-2.5 w-2.5 shrink-0 text-sky-400/80" />
                                          <span className="truncate font-mono">{branchLabel}</span>
                                        </span>
                                      ) : th.linked_task_id ? (
                                        <span className="truncate font-mono text-violet-300/90">
                                          {th.linked_task_id}
                                        </span>
                                      ) : null}
                                      {integrationWt?.worktree.Dirty && (
                                        <span
                                          className="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400"
                                          title="Modified files"
                                        />
                                      )}
                                      {threadPR && (
                                        <span
                                          className={cn(
                                            'ml-auto inline-flex items-center gap-0.5 font-mono text-[9px] px-1 rounded border shrink-0',
                                            threadPR.CIStatus === 'passing'
                                              ? 'text-emerald-300 border-emerald-500/30 bg-emerald-500/10'
                                              : 'text-amber-300 border-amber-500/30 bg-amber-500/10',
                                          )}
                                        >
                                          <GitPullRequest className="h-2.5 w-2.5" />#{threadPR.ExternalID}
                                        </span>
                                      )}
                                    </div>
                                  );
                                })()}
                              </button>

                              {/* Nested Child Worktrees (└) */}
                              {childWts.length > 0 && (
                                <div className="space-y-0.5 pl-3">
                                  {childWts.map((cw) => {
                                    const isChildActive =
                                      activeSelection.kind === 'thread' &&
                                      activeSelection.projectId === pid &&
                                      activeSelection.threadId === th.id &&
                                      activeSelection.worktreeId === cw.worktree.ID;
                                    const shortBranch = cw.worktree.BranchName.replace(/^feature\//, '');
                                    return (
                                      <button
                                        key={cw.worktree.ID}
                                        type="button"
                                        onClick={() => onSelectThread(pid, th.id, cw.worktree.ID)}
                                        className={cn(
                                          'w-full flex items-center gap-1.5 rounded px-1.5 py-1 text-left text-[11px] transition-colors cursor-pointer',
                                          isChildActive
                                            ? 'bg-primary/15 text-violet-200 ring-1 ring-primary/30'
                                            : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                                        )}
                                      >
                                        <span className="font-mono text-muted-foreground/60">└</span>
                                        <GitBranch className="h-3 w-3 shrink-0 text-sky-400/80" />
                                        <span className="truncate font-mono text-[10.5px]">{shortBranch}</span>
                                        {cw.metadata?.owner_bot_id && (
                                          <span className="ml-auto inline-flex items-center gap-0.5 text-[9px] text-muted-foreground/80">
                                            <Cpu className="h-2.5 w-2.5" />@{cw.metadata.owner_bot_id}
                                          </span>
                                        )}
                                        {cw.worktree.Dirty && (
                                          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400" />
                                        )}
                                      </button>
                                    );
                                  })}
                                </div>
                              )}
                            </div>
                          );
                        })
                      )}

                      {/* Per-project Bots membership toggle inside Sidebar */}
                      {bots.some((b) => b.enabled) && (
                        <div className="pt-1">
                          {(() => {
                            const globalEnabledBots = bots.filter((b) => b.enabled);
                            const activeInProj = globalEnabledBots.filter((b) => isBotEnabledForProject(b, pid));
                            const botsOpen = Boolean(expandedProjectBots[pid]);
                            return (
                              <div className="rounded-md border border-border/50 bg-background/30">
                                <button
                                  type="button"
                                  onClick={() => dispatch({ type: 'toggle_project_bots', projectId: pid })}
                                  className="w-full flex items-center justify-between px-2 py-1 text-[10.5px] text-muted-foreground hover:text-foreground cursor-pointer"
                                >
                                  <span className="inline-flex items-center gap-1.5">
                                    {botsOpen ? (
                                      <ChevronDown className="h-2.5 w-2.5" />
                                    ) : (
                                      <ChevronRight className="h-2.5 w-2.5" />
                                    )}
                                    <Bot className="h-3 w-3 text-violet-400/80" />
                                    <span>Project bots</span>
                                  </span>
                                  <span className="font-mono text-[9.5px]">
                                    {activeInProj.length}/{globalEnabledBots.length}
                                  </span>
                                </button>
                                {botsOpen && (
                                  <div className="space-y-0.5 border-t border-border/40 px-1.5 py-1">
                                    {globalEnabledBots.map((bot) => {
                                      const included = isBotEnabledForProject(bot, pid);
                                      return (
                                        <div
                                          key={bot.id}
                                          className="flex items-center justify-between gap-1.5 rounded px-1 py-0.5 text-[11px] hover:bg-accent/40"
                                        >
                                          <button
                                            type="button"
                                            onClick={() => onSelectBot(bot.id)}
                                            className={cn(
                                              'flex min-w-0 flex-1 items-center gap-1.5 text-left cursor-pointer',
                                              !included && 'opacity-50 line-through',
                                            )}
                                          >
                                            <Avatar
                                              label={bot.avatar || bot.name}
                                              src={bot.avatar_image || undefined}
                                              size="xs"
                                            />
                                            <span className="truncate">{bot.name}</span>
                                          </button>
                                          {onToggleBotInProject && (
                                            <button
                                              type="button"
                                              onClick={() => void onToggleBotInProject(bot, pid, !included)}
                                              title={
                                                included
                                                  ? `Remove ${bot.name} from ${entry.project.name}`
                                                  : `Add ${bot.name} to ${entry.project.name}`
                                              }
                                              aria-label={
                                                included
                                                  ? `Remove ${bot.name} from ${entry.project.name}`
                                                  : `Add ${bot.name} to ${entry.project.name}`
                                              }
                                              className={cn(
                                                'flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors cursor-pointer',
                                                included
                                                  ? 'border-primary bg-primary text-primary-foreground'
                                                  : 'border-border bg-background text-muted-foreground hover:border-primary/60',
                                              )}
                                            >
                                              {included && <Check className="h-2.5 w-2.5" />}
                                            </button>
                                          )}
                                        </div>
                                      );
                                    })}
                                  </div>
                                )}
                              </div>
                            );
                          })()}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </section>
      </div>

      {pendingArchive && onArchiveThread && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Archive thread"
          className="fixed inset-0 z-[85] flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
          onClick={() => {
            if (!archiving) setPendingArchive(null);
          }}
        >
          <div
            className="w-full max-w-sm rounded-xl border border-border bg-card p-5 shadow-2xl space-y-3"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="text-sm font-semibold text-foreground">Archive thread?</div>
            <p className="text-xs text-muted-foreground leading-relaxed">
              <span className="font-medium text-foreground">{pendingArchive.title}</span> will be hidden from the
              sidebar and any active bot turns in this thread will be stopped.
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <Button size="sm" variant="ghost" disabled={archiving} onClick={() => setPendingArchive(null)}>
                Cancel
              </Button>
              <Button
                size="sm"
                variant="destructive"
                disabled={archiving}
                onClick={async () => {
                  setArchiving(true);
                  try {
                    await onArchiveThread(pendingArchive.projectId, pendingArchive.threadId);
                    setPendingArchive(null);
                  } finally {
                    setArchiving(false);
                  }
                }}
              >
                {archiving ? 'Archiving…' : 'Archive'}
              </Button>
            </div>
          </div>
        </div>
      )}
    </aside>
  );
}
