import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Database,
  HardDrive,
  RefreshCw,
  RotateCcw,
  Save,
  ShieldCheck,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { pushErrorToast, pushToast } from '@/shared/ui/toast';
import { daemonKeys } from '@/shared/api/keys';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  PurgeResponseDTO,
  RetentionPolicyDTO,
  RetentionSnapshotDTO,
  TableStorageStatDTO,
} from '@/shared/api/types';
import { cn, formatRelativeTime } from '@/shared/lib/utils';

export interface StorageRetentionPanelProps {
  transport?: DaemonTransport | null;
}

const DEFAULT_POLICY: RetentionPolicyDTO = {
  enabled: true,
  event_journal_days: 14,
  sessions_days: 30,
  notifications_days: 30,
  telemetry_days: 60,
  activity_traces_days: 30,
  vacuum_after_purge: true,
};

interface RetentionFieldSpec {
  key: keyof Pick<
    RetentionPolicyDTO,
    | 'event_journal_days'
    | 'sessions_days'
    | 'notifications_days'
    | 'telemetry_days'
    | 'activity_traces_days'
  >;
  label: string;
  description: string;
  defaultDays: number;
}

const RETENTION_FIELDS: RetentionFieldSpec[] = [
  {
    key: 'event_journal_days',
    label: 'Agent Event Journal',
    description: 'Tool calls, shell summaries, and lifecycle events in event_journal',
    defaultDays: 14,
  },
  {
    key: 'sessions_days',
    label: 'Closed Sessions & Dispatch History',
    description: 'Closed harness sessions, settled dispatch intents/outcomes, and old context manifests',
    defaultDays: 30,
  },
  {
    key: 'notifications_days',
    label: 'Read Notifications & Resolved Approvals',
    description: 'Dismissed/read inbox notifications and executed/dismissed/expired approval cards',
    defaultDays: 30,
  },
  {
    key: 'telemetry_days',
    label: 'Telemetry & Verification Runs',
    description: 'Historical token usage telemetry events and unreferenced verification run records',
    defaultDays: 60,
  },
  {
    key: 'activity_traces_days',
    label: 'Chat Activity Traces',
    description: 'Clears bulky tool/reasoning trace payloads (collapsible_json) while keeping all chat message text intact',
    defaultDays: 30,
  },
];

export function formatStorageBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb < 10 ? kb.toFixed(1) : Math.round(kb)} KB`;
  const mb = kb / 1024;
  if (mb < 1024) return `${mb < 10 ? mb.toFixed(2) : mb.toFixed(1)} MB`;
  const gb = mb / 1024;
  return `${gb.toFixed(2)} GB`;
}

function policyDaysForTable(tbl: TableStorageStatDTO, policy: RetentionPolicyDTO): number | null {
  switch (tbl.category) {
    case 'event_journal':
      return policy.event_journal_days;
    case 'sessions':
      return policy.sessions_days;
    case 'notifications':
      return policy.notifications_days;
    case 'telemetry':
      return policy.telemetry_days;
    case 'activity_traces':
      return policy.activity_traces_days;
    default:
      return null;
  }
}

function policiesEqual(a: RetentionPolicyDTO, b: RetentionPolicyDTO): boolean {
  return (
    a.enabled === b.enabled &&
    a.event_journal_days === b.event_journal_days &&
    a.sessions_days === b.sessions_days &&
    a.notifications_days === b.notifications_days &&
    a.telemetry_days === b.telemetry_days &&
    a.activity_traces_days === b.activity_traces_days &&
    a.vacuum_after_purge === b.vacuum_after_purge
  );
}

export function StorageRetentionPanel({ transport }: StorageRetentionPanelProps) {
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<RetentionPolicyDTO>(DEFAULT_POLICY);
  const [showEmptyTables, setShowEmptyTables] = useState(false);

  const snapshotQuery = useQuery({
    queryKey: daemonKeys.storageRetention(),
    enabled: Boolean(transport),
    queryFn: () => transport!.request<RetentionSnapshotDTO>('GET', '/api/v1/storage/retention'),
  });

  const serverPolicy = snapshotQuery.data?.policy ?? DEFAULT_POLICY;
  const serverDefaults = snapshotQuery.data?.defaults ?? DEFAULT_POLICY;

  useEffect(() => {
    if (snapshotQuery.data?.policy) {
      setDraft(snapshotQuery.data.policy);
    }
  }, [snapshotQuery.data?.policy]);

  const isDirty = useMemo(() => !policiesEqual(draft, serverPolicy), [draft, serverPolicy]);

  const saveMutation = useMutation({
    mutationFn: async (next: RetentionPolicyDTO) => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<RetentionSnapshotDTO>('PUT', '/api/v1/storage/retention', next);
    },
    onSuccess: (updated) => {
      queryClient.setQueryData(daemonKeys.storageRetention(), updated);
      setDraft(updated.policy);
      pushToast({
        title: 'Retention settings saved',
        description: updated.policy.enabled
          ? 'Automatic daily purge is enabled.'
          : 'Automatic purge is paused (manual purge still available).',
        variant: 'success',
      });
    },
    onError: (err) => {
      pushErrorToast(
        'Could not save retention settings',
        err instanceof Error ? err.message : String(err),
      );
    },
  });

  const purgeMutation = useMutation({
    mutationFn: async () => {
      if (!transport) throw new Error('Daemon unavailable');
      return transport.request<PurgeResponseDTO>('POST', '/api/v1/storage/retention/purge', {});
    },
    onSuccess: (resp) => {
      void queryClient.invalidateQueries({ queryKey: daemonKeys.storageRetention() });
      const reclaimed = resp.result.bytes_reclaimed;
      pushToast({
        title: 'Database purge completed',
        description:
          resp.result.total_affected > 0 || reclaimed > 0
            ? `Cleaned ${resp.result.total_affected.toLocaleString()} item(s)${reclaimed > 0 ? ` · reclaimed ${formatStorageBytes(reclaimed)}` : ''}${resp.result.vacuum_ran ? ' · compacted' : ''}`
            : 'No expired records matched the current retention window.',
        variant: 'success',
      });
    },
    onError: (err) => {
      pushErrorToast(
        'Database purge failed',
        err instanceof Error ? err.message : String(err),
      );
    },
  });

  const stats = snapshotQuery.data?.stats;
  const lastRun = snapshotQuery.data?.last_run;
  const tables = stats?.tables ?? [];
  const visibleTables = useMemo(
    () => (showEmptyTables ? tables : tables.filter((t) => t.row_count > 0 || t.size_bytes > 0)),
    [showEmptyTables, tables],
  );
  const maxTableBytes = useMemo(
    () => Math.max(1, ...visibleTables.map((t) => t.size_bytes)),
    [visibleTables],
  );
  const totalMeasuredTableBytes = useMemo(
    () => Math.max(1, tables.reduce((acc, t) => acc + t.size_bytes, 0)),
    [tables],
  );

  const updateDays = (key: RetentionFieldSpec['key'], raw: string) => {
    const parsed = Number.parseInt(raw, 10);
    const clamped = Number.isNaN(parsed) ? 0 : Math.max(0, Math.min(3650, parsed));
    setDraft((prev) => ({ ...prev, [key]: clamped }));
  };

  if (!transport) {
    return (
      <div className="rounded-xl border border-border bg-card p-4 text-xs text-muted-foreground">
        Connect to a running Conduit daemon to inspect database table sizes and configure retention policies.
      </div>
    );
  }

  return (
    <div className="space-y-5">
      {/* ── DATABASE OVERVIEW ── */}
      <section className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-xs font-medium text-muted-foreground">SQLite Database Footprint</h2>
            {stats?.db_path && (
              <p className="mt-0.5 font-mono text-[10.5px] text-muted-foreground/80 truncate max-w-lg">
                {stats.db_path}
              </p>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={snapshotQuery.isFetching}
              onClick={() => void snapshotQuery.refetch()}
              className="h-7 gap-1 px-2.5 text-[11px]"
            >
              <RefreshCw className={cn('h-3 w-3', snapshotQuery.isFetching && 'animate-spin')} />
              <span>Refresh</span>
            </Button>
            <Button
              type="button"
              size="sm"
              variant="default"
              disabled={purgeMutation.isPending || saveMutation.isPending}
              onClick={() => purgeMutation.mutate()}
              className="h-7 gap-1 px-2.5 text-[11px]"
            >
              <Trash2 className="h-3 w-3" />
              <span>{purgeMutation.isPending ? 'Purging…' : 'Purge & Compact Now'}</span>
            </Button>
          </div>
        </div>

        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
          <div className="rounded-xl border border-border bg-card px-3.5 py-2.5">
            <div className="flex items-center gap-1.5 text-[10.5px] text-muted-foreground">
              <HardDrive className="h-3 w-3 text-sky-400" />
              <span>Total Size</span>
            </div>
            <div className="mt-1 font-mono text-sm font-semibold text-foreground">
              {stats ? formatStorageBytes(stats.total_bytes) : '—'}
            </div>
            {stats && (
              <div className="mt-0.5 text-[10px] text-muted-foreground">
                DB {formatStorageBytes(stats.db_file_bytes)} · WAL {formatStorageBytes(stats.wal_file_bytes)}
              </div>
            )}
          </div>

          <div className="rounded-xl border border-border bg-card px-3.5 py-2.5">
            <div className="flex items-center gap-1.5 text-[10.5px] text-muted-foreground">
              <Sparkles className="h-3 w-3 text-violet-400" />
              <span>Activity Traces</span>
            </div>
            <div className="mt-1 font-mono text-sm font-semibold text-foreground">
              {stats ? formatStorageBytes(stats.activity_traces_bytes) : '—'}
            </div>
            <div className="mt-0.5 text-[10px] text-muted-foreground">
              {stats ? `${stats.activity_traces_rows.toLocaleString()} bot messages` : 'collapsible_json'}
            </div>
          </div>

          <div className="rounded-xl border border-border bg-card px-3.5 py-2.5">
            <div className="flex items-center gap-1.5 text-[10.5px] text-muted-foreground">
              <Database className="h-3 w-3 text-amber-400" />
              <span>Reclaimable Pages</span>
            </div>
            <div className="mt-1 font-mono text-sm font-semibold text-foreground">
              {stats ? formatStorageBytes(stats.freelist_bytes) : '—'}
            </div>
            <div className="mt-0.5 text-[10px] text-muted-foreground">
              SQLite freelist
            </div>
          </div>

          <div className="rounded-xl border border-border bg-card px-3.5 py-2.5">
            <div className="flex items-center gap-1.5 text-[10.5px] text-muted-foreground">
              <ShieldCheck className="h-3 w-3 text-emerald-400" />
              <span>Last Purge</span>
            </div>
            <div className="mt-1 text-xs font-semibold text-foreground truncate">
              {lastRun ? formatRelativeTime(lastRun.ran_at) : 'Not run yet'}
            </div>
            <div className="mt-0.5 text-[10px] text-muted-foreground truncate">
              {lastRun
                ? `${lastRun.total_affected.toLocaleString()} cleaned · ${formatStorageBytes(lastRun.bytes_reclaimed)} freed`
                : 'Runs on startup & every 24h'}
            </div>
          </div>
        </div>
      </section>

      {/* ── RETENTION SETTINGS ── */}
      <section className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-xs font-medium text-muted-foreground">Retention Policy</h2>
            <p className="text-[11px] text-muted-foreground/80">
              Configure how many days transient records stay in SQLite. Set <code className="font-mono text-foreground">0</code> to keep a category forever.
            </p>
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={policiesEqual(draft, serverDefaults)}
              onClick={() => setDraft(serverDefaults)}
              className="h-7 gap-1 px-2 text-[11px]"
            >
              <RotateCcw className="h-3 w-3" />
              <span>Reset defaults</span>
            </Button>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={!isDirty || saveMutation.isPending}
              onClick={() => saveMutation.mutate(draft)}
              className="h-7 gap-1 px-2.5 text-[11px]"
            >
              <Save className="h-3 w-3" />
              <span>{saveMutation.isPending ? 'Saving…' : 'Save'}</span>
            </Button>
          </div>
        </div>

        <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
          <div className="flex items-center justify-between gap-4 px-4 py-3">
            <div className="min-w-0">
              <div className="text-xs font-medium text-foreground">Automatic daily purge</div>
              <div className="mt-0.5 text-[11px] text-muted-foreground">
                Run retention cleanup automatically 30s after daemon startup and every 24 hours
              </div>
            </div>
            <Switch
              checked={draft.enabled}
              onCheckedChange={(v) => setDraft((prev) => ({ ...prev, enabled: v }))}
              aria-label="Automatic daily purge"
            />
          </div>

          <div className="flex items-center justify-between gap-4 px-4 py-3">
            <div className="min-w-0">
              <div className="text-xs font-medium text-foreground">Compact database (VACUUM) after purge</div>
              <div className="mt-0.5 text-[11px] text-muted-foreground">
                Checkpoint WAL and reclaim free SQLite pages back to disk when rows are removed
              </div>
            </div>
            <Switch
              checked={draft.vacuum_after_purge}
              onCheckedChange={(v) => setDraft((prev) => ({ ...prev, vacuum_after_purge: v }))}
              aria-label="Compact database after purge"
            />
          </div>

          {RETENTION_FIELDS.map((field) => {
            const val = draft[field.key];
            return (
              <div key={field.key} className="flex items-center justify-between gap-4 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-medium text-foreground">{field.label}</span>
                    <span className="text-[10px] font-mono text-muted-foreground">
                      default {field.defaultDays}d
                    </span>
                  </div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">{field.description}</div>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <Input
                    type="number"
                    min={0}
                    max={3650}
                    value={String(val)}
                    onChange={(e) => updateDays(field.key, e.target.value)}
                    aria-label={field.label}
                    className="h-7.5 w-20 text-right font-mono text-xs bg-background/80"
                  />
                  <span className="w-10 text-[11px] text-muted-foreground">
                    {val === 0 ? 'forever' : 'days'}
                  </span>
                </div>
              </div>
            );
          })}
        </div>

        <div className="rounded-lg border border-emerald-500/25 bg-emerald-500/5 px-3.5 py-2 text-[11px] text-muted-foreground">
          <span className="font-medium text-emerald-300">Always protected:</span> Project &amp; Bot Memory, chat
          message text, threads, notes, handovers, TODOs, Kanban cards, automations, and scheduled tasks are never
          purged automatically.
        </div>
      </section>

      {/* ── PER-TABLE SIZE BREAKDOWN ── */}
      <section className="space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 className="text-xs font-medium text-muted-foreground">
              Database Tables ({visibleTables.length}/{tables.length})
            </h2>
            {stats?.size_method && (
              <Badge variant="outline" className="text-[9.5px] font-mono">
                {stats.size_method === 'dbstat' ? 'exact page size' : 'estimated payload'}
              </Badge>
            )}
          </div>
          <label className="inline-flex items-center gap-1.5 text-[11px] text-muted-foreground cursor-pointer select-none">
            <Switch
              checked={showEmptyTables}
              onCheckedChange={setShowEmptyTables}
              aria-label="Show empty tables"
            />
            <span>Show empty tables</span>
          </label>
        </div>

        <div className="rounded-xl border border-border bg-card overflow-hidden">
          {snapshotQuery.isLoading ? (
            <div className="px-4 py-6 text-center text-xs text-muted-foreground">
              Measuring SQLite tables…
            </div>
          ) : visibleTables.length === 0 ? (
            <div className="px-4 py-6 text-center text-xs text-muted-foreground">
              No non-empty tables found.
            </div>
          ) : (
            <div className="divide-y divide-border/60">
              {visibleTables.map((tbl) => {
                const days = policyDaysForTable(tbl, draft);
                const pct = Math.min(100, Math.round((tbl.size_bytes / totalMeasuredTableBytes) * 100));
                const barWidth = Math.max(tbl.size_bytes > 0 ? 2 : 0, Math.round((tbl.size_bytes / maxTableBytes) * 100));
                return (
                  <div key={tbl.name} className="px-4 py-2.5 space-y-1.5">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                      <div className="flex items-center gap-2 min-w-0">
                        <span className="font-medium text-foreground truncate">{tbl.label}</span>
                        <code className="rounded bg-secondary/70 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                          {tbl.name}
                        </code>
                        {tbl.name === 'chat_messages' && stats && stats.activity_traces_bytes > 0 && (
                          <span className="text-[10px] text-violet-300">
                            traces {formatStorageBytes(stats.activity_traces_bytes)}
                          </span>
                        )}
                      </div>

                      <div className="flex items-center gap-2.5 shrink-0">
                        {tbl.purgeable && days !== null ? (
                          <Badge
                            variant={days > 0 ? 'warning' : 'outline'}
                            className="text-[9.5px] font-mono"
                          >
                            {days > 0 ? `Auto-purge · ${days}d` : 'Keep forever'}
                          </Badge>
                        ) : (
                          <Badge variant="success" className="text-[9.5px]">
                            Protected
                          </Badge>
                        )}
                        <span className="w-16 text-right font-mono text-[11px] text-muted-foreground">
                          {tbl.row_count.toLocaleString()} rows
                        </span>
                        <span className="w-16 text-right font-mono text-xs font-medium text-foreground">
                          {formatStorageBytes(tbl.size_bytes)}
                        </span>
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-secondary/70">
                        <div
                          className={cn(
                            'h-full rounded-full transition-all',
                            tbl.purgeable ? 'bg-amber-400/80' : 'bg-sky-400/70',
                          )}
                          style={{ width: `${barWidth}%` }}
                        />
                      </div>
                      <span className="w-8 text-right font-mono text-[10px] text-muted-foreground">
                        {pct}%
                      </span>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
