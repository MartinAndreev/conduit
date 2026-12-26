import { useEffect, useMemo, useState } from 'react';
import {
  Bell,
  Bot,
  ChevronRight,
  Compass,
  Download,
  FlaskConical,
  GitBranch,
  Loader2,
  Menu,
  MessageSquare,
  Plus,
  Search,
  Shield,
  Sparkles,
  Terminal,
  Users,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { cn } from '@/shared/lib/utils';
import {
  GLOBAL_GROUP_PROJECT_ID,
  type ApprovalCardDTO,
  type CatalogEntryDTO,
  type EffectiveBotProfile,
  type ThreadDTO,
  type WSConnectionState,
  type WorktreeViewDTO,
} from '@/shared/api/types';

export interface MobileFeedViewProps {
  bots: EffectiveBotProfile[];
  botWorkingIds?: Record<string, boolean>;
  botUnreadCounts?: Record<string, number>;
  projects: CatalogEntryDTO[];
  threadsByProject: Record<string, ThreadDTO[]>;
  worktreesByProject: Record<string, WorktreeViewDTO[]>;
  threadWorkingKeys?: Record<string, boolean>;
  threadUnreadCounts?: Record<string, number>;
  approvals: ApprovalCardDTO[];
  wsState: WSConnectionState;
  machineName?: string;
  onSelectBot: (botId: string) => void;
  onSelectThread: (projectId: string, threadId: string, worktreeId?: string) => void;
  onOpenApprovals: () => void;
  onOpenSidebar?: () => void;
  onOpenNewChat: () => void;
  onOpenBotsDirectory: () => void;
}

interface FeedThreadEntry {
  projectId: string;
  projectName: string;
  thread: ThreadDTO;
  branchName?: string;
  isGlobal: boolean;
  isWorking: boolean;
  unread: number;
  updatedMs: number;
}

function formatCompactAge(iso?: string): string {
  if (!iso) return '';
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diffSec < 60) return 'now';
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h`;
  return `${Math.floor(diffHr / 24)}d`;
}

function botInitials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return 'B';
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[1][0]).toUpperCase();
}

const BOT_BADGE_COLORS: Record<string, string> = {
  architect: 'bg-indigo-600/90',
  assistant: 'bg-violet-600/90',
  coder: 'bg-sky-600/90',
  reviewer: 'bg-emerald-600/90',
  tester: 'bg-amber-600/90',
  security: 'bg-rose-600/90',
};

function renderBotGlyph(bot: EffectiveBotProfile) {
  switch ((bot.avatar || '').toLowerCase()) {
    case 'compass':
      return <Compass className="h-6 w-6" />;
    case 'sparkles':
      return <Sparkles className="h-6 w-6" />;
    case 'terminal':
      return <Terminal className="h-6 w-6" />;
    case 'flask':
      return <FlaskConical className="h-6 w-6" />;
    case 'shield':
      return <Shield className="h-6 w-6" />;
    default:
      return <span>{botInitials(bot.name)}</span>;
  }
}

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed'; platform: string }>;
}

/**
 * Orca-inspired Mobile Feed (Home) screen for phones (<640px / Tailscale PWA).
 * Surfaces bots, active working threads, pending approvals, recent threads, and
 * connected daemon host status in one thumb-friendly scrollable view.
 */
export function MobileFeedView({
  bots,
  botWorkingIds = {},
  botUnreadCounts = {},
  projects,
  threadsByProject,
  worktreesByProject,
  threadWorkingKeys = {},
  threadUnreadCounts = {},
  approvals,
  wsState,
  machineName,
  onSelectBot,
  onSelectThread,
  onOpenApprovals,
  onOpenSidebar,
  onOpenNewChat,
  onOpenBotsDirectory,
}: MobileFeedViewProps) {
  const [query, setQuery] = useState('');
  const [installPrompt, setInstallPrompt] = useState<BeforeInstallPromptEvent | null>(null);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onBeforeInstall = (e: Event) => {
      e.preventDefault();
      setInstallPrompt(e as BeforeInstallPromptEvent);
    };
    const onInstalled = () => setInstallPrompt(null);
    window.addEventListener('beforeinstallprompt', onBeforeInstall);
    window.addEventListener('appinstalled', onInstalled);
    return () => {
      window.removeEventListener('beforeinstallprompt', onBeforeInstall);
      window.removeEventListener('appinstalled', onInstalled);
    };
  }, []);

  const handleInstallApp = async () => {
    if (!installPrompt) return;
    await installPrompt.prompt();
    const choice = await installPrompt.userChoice;
    if (choice.outcome === 'accepted') {
      setInstallPrompt(null);
    }
  };

  const enabledBots = useMemo(() => bots.filter((b) => b.enabled), [bots]);
  const pendingApprovals = useMemo(
    () => approvals.filter((a) => a.status === 'pending'),
    [approvals],
  );

  const allThreads = useMemo<FeedThreadEntry[]>(() => {
    const out: FeedThreadEntry[] = [];
    const seen = new Set<string>();

    const pushProjectThreads = (projectId: string, projectName: string, isGlobal: boolean) => {
      const threads = (threadsByProject[projectId] ?? []).filter(
        (th) => (th.status || '').toLowerCase() !== 'archived',
      );
      const worktrees = worktreesByProject[projectId] ?? [];
      const wtById = new Map(worktrees.map((w) => [w.worktree.ID, w.worktree.BranchName]));
      for (const thread of threads) {
        const key = `${projectId}:${thread.id}`;
        if (seen.has(key)) continue;
        seen.add(key);
        const wtId = thread.integration_worktree_id;
        const branchName = wtId ? wtById.get(wtId) : undefined;
        out.push({
          projectId,
          projectName,
          thread,
          branchName,
          isGlobal,
          isWorking: Boolean(threadWorkingKeys[key]),
          unread: threadUnreadCounts[key] ?? 0,
          updatedMs: Date.parse(thread.updated_at || thread.created_at || '') || 0,
        });
      }
    };

    pushProjectThreads(GLOBAL_GROUP_PROJECT_ID, 'Global Group', true);
    for (const entry of projects) {
      pushProjectThreads(entry.project.id, entry.project.name, false);
    }

    return out.sort((a, b) => {
      if (a.isWorking !== b.isWorking) return a.isWorking ? -1 : 1;
      if (a.unread !== b.unread) return b.unread - a.unread;
      return b.updatedMs - a.updatedMs;
    });
  }, [projects, threadsByProject, worktreesByProject, threadWorkingKeys, threadUnreadCounts]);

  const normalizedQuery = query.trim().toLowerCase();

  const filteredBots = useMemo(() => {
    if (!normalizedQuery) return enabledBots;
    return enabledBots.filter(
      (b) =>
        b.name.toLowerCase().includes(normalizedQuery) ||
        b.handle.toLowerCase().includes(normalizedQuery) ||
        b.role.toLowerCase().includes(normalizedQuery),
    );
  }, [enabledBots, normalizedQuery]);

  const filteredThreads = useMemo(() => {
    if (!normalizedQuery) return allThreads;
    return allThreads.filter(
      (item) =>
        item.thread.title.toLowerCase().includes(normalizedQuery) ||
        item.projectName.toLowerCase().includes(normalizedQuery) ||
        (item.branchName && item.branchName.toLowerCase().includes(normalizedQuery)),
    );
  }, [allThreads, normalizedQuery]);

  const workingThreads = useMemo(
    () => filteredThreads.filter((item) => item.isWorking),
    [filteredThreads],
  );
  const recentThreads = useMemo(
    () => filteredThreads.filter((item) => !item.isWorking).slice(0, 12),
    [filteredThreads],
  );

  const hostLabel = machineName || (typeof window !== 'undefined' ? window.location.hostname : 'This Machine');

  return (
    <div className="flex h-full w-full min-w-0 max-w-full flex-col overflow-x-hidden bg-background text-foreground">
      {/* Top Feed Header */}
      <header className="flex min-h-12 shrink-0 items-center justify-between px-3 pt-[max(0.25rem,env(safe-area-inset-top))]">
        <div className="flex items-center gap-2 min-w-0">
          {onOpenSidebar && (
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label="Open sidebar menu"
              title="Open sidebar"
              onClick={onOpenSidebar}
              className="h-9 w-9 shrink-0 text-muted-foreground hover:text-foreground"
            >
              <Menu className="h-5 w-5" />
            </Button>
          )}
          <h1 className="text-xl font-bold tracking-tight text-foreground truncate">Feed</h1>
        </div>
        <div className="flex items-center gap-1.5">
          {installPrompt && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => void handleInstallApp()}
              className="h-8 gap-1.5 rounded-full px-3 text-xs"
            >
              <Download className="h-3.5 w-3.5" />
              <span>Install App</span>
            </Button>
          )}
        </div>
      </header>

      {/* Main Scrollable Feed Content */}
      <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-3 space-y-5">
        {/* Bot Avatars Horizontal Strip */}
        <section aria-label="Bots">
          <div className="flex items-start gap-4 overflow-x-auto pb-1 pt-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
            {filteredBots.map((bot) => {
              const working = Boolean(botWorkingIds[bot.id]);
              const unread = botUnreadCounts[bot.id] ?? 0;
              return (
                <button
                  key={bot.id}
                  type="button"
                  onClick={() => onSelectBot(bot.id)}
                  className="flex w-[64px] shrink-0 flex-col items-center gap-1.5 cursor-pointer group"
                >
                  <div className="relative">
                    {bot.avatar_image ? (
                      <img
                        src={bot.avatar_image}
                        alt={bot.name}
                        className="h-14 w-14 rounded-full object-cover ring-2 ring-border/70 group-active:scale-95 transition-transform"
                      />
                    ) : (
                      <div
                        className={cn(
                          'flex h-14 w-14 items-center justify-center rounded-full text-sm font-bold text-white ring-2 ring-border/70 group-active:scale-95 transition-transform',
                          BOT_BADGE_COLORS[bot.id] ?? 'bg-violet-600/85',
                        )}
                      >
                        {renderBotGlyph(bot)}
                      </div>
                    )}
                    <span
                      className={cn(
                        'absolute bottom-0 right-0 h-3.5 w-3.5 rounded-full border-2 border-background',
                        working ? 'bg-amber-400 animate-pulse' : 'bg-emerald-500',
                      )}
                    />
                    {unread > 0 && (
                      <span className="absolute -right-0.5 -top-0.5 flex h-5 min-w-5 items-center justify-center rounded-full bg-primary px-1 text-[10px] font-bold text-primary-foreground shadow">
                        {unread > 99 ? '99+' : unread}
                      </span>
                    )}
                  </div>
                  <span className="w-full truncate text-center text-[11.5px] font-medium text-foreground/90">
                    {bot.name}
                  </span>
                </button>
              );
            })}

            <button
              type="button"
              onClick={onOpenBotsDirectory}
              className="flex w-[64px] shrink-0 flex-col items-center gap-1.5 cursor-pointer group"
            >
              <div className="flex h-14 w-14 items-center justify-center rounded-full border border-dashed border-border bg-card/60 text-muted-foreground group-active:scale-95 transition-transform">
                <Bot className="h-5 w-5" />
              </div>
              <span className="w-full truncate text-center text-[11.5px] font-medium text-muted-foreground">
                All Bots
              </span>
            </button>
          </div>
        </section>

        {/* Pending Approvals Alert */}
        {pendingApprovals.length > 0 && (
          <section aria-label="Pending approvals">
            <button
              type="button"
              onClick={onOpenApprovals}
              className="flex w-full items-center justify-between gap-3 rounded-2xl border border-amber-500/40 bg-amber-500/10 px-3.5 py-3 text-left active:bg-amber-500/15 transition-colors cursor-pointer"
            >
              <div className="flex items-center gap-3 min-w-0">
                <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-500/20 text-amber-400">
                  <Bell className="h-4 w-4" />
                </div>
                <div className="min-w-0">
                  <div className="text-sm font-semibold text-amber-200">
                    {pendingApprovals.length}{' '}
                    {pendingApprovals.length === 1 ? 'Approval waiting' : 'Approvals waiting'}
                  </div>
                  <div className="truncate text-xs text-muted-foreground">
                    {pendingApprovals[0].summary || pendingApprovals[0].tool_name}
                  </div>
                </div>
              </div>
              <ChevronRight className="h-4 w-4 shrink-0 text-amber-300" />
            </button>
          </section>
        )}

        {/* Working Section */}
        {workingThreads.length > 0 && (
          <section aria-label="Working sessions" className="space-y-2">
            <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
              Working
            </h2>
            <div className="space-y-1.5">
              {workingThreads.map((item) => (
                <button
                  key={`${item.projectId}:${item.thread.id}`}
                  type="button"
                  onClick={() =>
                    onSelectThread(item.projectId, item.thread.id, item.thread.integration_worktree_id)
                  }
                  className="flex w-full items-center justify-between gap-3 rounded-xl border border-border/70 bg-card/70 px-3 py-2.5 text-left active:bg-accent/50 transition-colors cursor-pointer"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <Loader2 className="h-4 w-4 shrink-0 animate-spin text-amber-400" />
                    <div className="min-w-0">
                      <div className="truncate text-sm font-medium text-foreground">
                        {item.branchName || item.thread.title}
                      </div>
                      <div className="truncate text-xs text-muted-foreground">
                        {item.projectName}
                      </div>
                    </div>
                  </div>
                  <span className="shrink-0 text-[11px] font-mono text-muted-foreground">
                    {formatCompactAge(item.thread.updated_at || item.thread.created_at)}
                  </span>
                </button>
              ))}
            </div>
          </section>
        )}

        {/* Recent Threads / Sessions */}
        <section aria-label="Recent threads" className="space-y-2">
          <div className="flex items-center justify-between">
            <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
              Threads
            </h2>
            <span className="text-[11px] text-muted-foreground">{filteredThreads.length}</span>
          </div>
          {recentThreads.length === 0 ? (
            <div className="rounded-xl border border-dashed border-border/80 bg-card/40 px-4 py-5 text-center text-xs text-muted-foreground">
              {normalizedQuery ? 'No matching threads found.' : 'No threads yet. Tap + to start a chat.'}
            </div>
          ) : (
            <div className="divide-y divide-border/50 rounded-2xl border border-border/70 bg-card/50 overflow-hidden">
              {recentThreads.map((item) => (
                <button
                  key={`${item.projectId}:${item.thread.id}`}
                  type="button"
                  onClick={() =>
                    onSelectThread(item.projectId, item.thread.id, item.thread.integration_worktree_id)
                  }
                  className="flex w-full items-center justify-between gap-3 px-3.5 py-3 text-left active:bg-accent/50 transition-colors cursor-pointer"
                >
                  <div className="flex items-center gap-3 min-w-0">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-secondary/70 text-muted-foreground">
                      {item.isGlobal ? (
                        <Users className="h-4 w-4 text-violet-400" />
                      ) : item.branchName ? (
                        <GitBranch className="h-4 w-4 text-sky-400" />
                      ) : (
                        <MessageSquare className="h-4 w-4" />
                      )}
                    </div>
                    <div className="min-w-0">
                      <div className="truncate text-sm font-medium text-foreground">
                        {item.thread.title}
                      </div>
                      <div className="flex items-center gap-1.5 truncate text-xs text-muted-foreground">
                        <span className="truncate">{item.projectName}</span>
                        {item.branchName && (
                          <span className="truncate font-mono text-[10.5px] text-sky-400/90">
                            · {item.branchName}
                          </span>
                        )}
                      </div>
                    </div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    {item.unread > 0 && (
                      <Badge variant="default" className="h-5 min-w-5 justify-center px-1.5 text-[10px]">
                        {item.unread}
                      </Badge>
                    )}
                    <span className="text-[11px] text-muted-foreground">
                      {formatCompactAge(item.thread.updated_at || item.thread.created_at)}
                    </span>
                  </div>
                </button>
              ))}
            </div>
          )}
        </section>

        {/* Computers / Daemon Host */}
        <section aria-label="Computers" className="space-y-2">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            Computers
          </h2>
          <div className="rounded-2xl border border-border/70 bg-card/50 px-3.5 py-3 flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <span
                className={cn(
                  'h-2.5 w-2.5 shrink-0 rounded-full',
                  wsState === 'connected'
                    ? 'bg-emerald-500'
                    : wsState === 'reconnecting'
                      ? 'bg-amber-400 animate-pulse'
                      : 'bg-destructive',
                )}
              />
              <span className="truncate text-sm font-medium text-foreground">{hostLabel}</span>
            </div>
            <span className="shrink-0 text-xs text-muted-foreground">
              {allThreads.length} active
            </span>
          </div>
        </section>
      </div>

      {/* Bottom Floating Search + Quick New Chat Bar */}
      <div className="shrink-0 border-t border-border/60 bg-background/95 px-3 py-2.5">
        <div className="flex items-center gap-2">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search bots or threads..."
              aria-label="Search bots or threads"
              className="h-10 w-full rounded-full border border-border bg-card pl-9 pr-8 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none"
            />
            {query && (
              <button
                type="button"
                aria-label="Clear search"
                onClick={() => setQuery('')}
                className="absolute right-2.5 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
              >
                <X className="h-4 w-4" />
              </button>
            )}
          </div>
          <Button
            type="button"
            size="icon"
            aria-label="Start new chat"
            onClick={onOpenNewChat}
            className="h-10 w-10 shrink-0 rounded-full"
          >
            <Plus className="h-5 w-5" />
          </Button>
        </div>
      </div>
    </div>
  );
}
