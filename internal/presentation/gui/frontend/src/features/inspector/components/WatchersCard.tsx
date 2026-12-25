import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Bot, Clock, GitPullRequest, PauseCircle, Terminal, X } from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { daemonKeys } from '@/shared/api/keys';
import type { DaemonTransport } from '@/shared/api/http';

export interface WatcherDTO {
  id: string;
  project_id: string;
  thread_id: string;
  requested_by_bot_id: string;
  target_bot_id: string;
  kind: 'timer' | 'pr_ci' | 'bot_turn' | 'terminal_idle';
  prompt: string;
  run_at?: string;
  pr_number?: number;
  ci_condition?: 'finished' | 'passed' | 'failed';
  trigger_bot_id?: string;
  terminal_id?: string;
  status: 'active' | 'waiting_resume' | 'triggered' | 'expired' | 'cancelled';
  status_detail?: string;
  expires_at: string;
  created_at: string;
}

export interface WatchersCardProps {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
}

function formatDue(iso?: string): string {
  if (!iso) return '';
  const diffSec = Math.round((Date.parse(iso) - Date.now()) / 1000);
  if (Number.isNaN(diffSec)) return '';
  if (diffSec <= 0) return 'due now';
  if (diffSec < 60) return `in ${diffSec}s`;
  const m = Math.round(diffSec / 60);
  if (m < 60) return `in ${m}m`;
  return `in ${Math.round(m / 60)}h`;
}

export function WatchersCard({ transport, projectId, threadId }: WatchersCardProps) {
  const qc = useQueryClient();
  const enabled = Boolean(transport && projectId && threadId);

  const query = useQuery({
    queryKey: [...daemonKeys.all, 'watchers', projectId ?? '', threadId ?? ''],
    enabled,
    refetchInterval: 15000,
    queryFn: async () => {
      const res = await transport!.request<{ watchers: WatcherDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId!)}/threads/${encodeURIComponent(threadId!)}/watchers`,
      );
      return res.watchers ?? [];
    },
  });

  const cancelMut = useMutation({
    mutationFn: async (watcherId: string) => {
      await transport!.request('DELETE', `/api/v1/watchers/${encodeURIComponent(watcherId)}`);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: [...daemonKeys.all, 'watchers'] });
    },
  });

  const active = query.data ?? [];
  if (active.length === 0) return null;

  return (
    <section aria-label="Active Watchers" className="space-y-1.5">
      <div className="flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <Clock className="h-3 w-3 text-amber-400" />
          <span>Active Watchers</span>
        </span>
        <span>{active.length}</span>
      </div>
      <div className="space-y-1.5">
        {active.map((w) => {
          const Icon =
            w.kind === 'pr_ci'
              ? GitPullRequest
              : w.kind === 'bot_turn'
                ? Bot
                : w.kind === 'terminal_idle'
                  ? Terminal
                  : Clock;
          const label =
            w.kind === 'pr_ci'
              ? `PR #${w.pr_number ?? '?'} CI (${w.ci_condition || 'finished'})`
              : w.kind === 'bot_turn'
                ? `After @${w.trigger_bot_id}`
                : w.kind === 'terminal_idle'
                  ? `Terminal ${w.terminal_id}`
                  : `Timer ${formatDue(w.run_at)}`;
          return (
            <div
              key={w.id}
              className="rounded-md border border-amber-500/30 bg-amber-500/5 px-2.5 py-2 text-[11px] space-y-1"
            >
              <div className="flex items-center justify-between gap-1.5">
                <span className="inline-flex items-center gap-1.5 font-medium text-foreground min-w-0 truncate">
                  <Icon className="h-3 w-3 shrink-0 text-amber-400" />
                  <span className="truncate">{label}</span>
                </span>
                <div className="flex items-center gap-1 shrink-0">
                  {w.status === 'waiting_resume' && (
                    <Badge variant="secondary" className="h-4 px-1 text-[9px] gap-0.5">
                      <PauseCircle className="h-2.5 w-2.5" />
                      Paused
                    </Badge>
                  )}
                  <button
                    type="button"
                    aria-label={`Cancel watcher ${w.id}`}
                    disabled={cancelMut.isPending}
                    onClick={() => cancelMut.mutate(w.id)}
                    className="rounded p-0.5 text-muted-foreground hover:bg-destructive/15 hover:text-destructive cursor-pointer"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </div>
              </div>
              <p className="text-[10.5px] text-muted-foreground line-clamp-2">{w.prompt}</p>
              <div className="font-mono text-[9.5px] text-violet-300/80">
                wakes @{w.target_bot_id}
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
