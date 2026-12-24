import { useReducer } from 'react';
import {
  Check,
  Copy,
  Globe,
  KeyRound,
  Laptop,
  Loader2,
  LogOut,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Smartphone,
  Trash2,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import type { DaemonTransport } from '@/shared/api/http';
import { useRemoteStatus } from '../api/queries';
import { useRemoteMutations } from '../api/commands';
import type { IssuedRemoteTokenDTO, RemoteStatusDTO, RemoteTransportMode } from '../api/types';

export interface RemoteAccessPanelProps {
  transport?: DaemonTransport | null;
  mockStatus?: RemoteStatusDTO;
  embeddedInSettings?: boolean;
}

interface RemoteUIState {
  deviceLabel: string;
  portDraft: string;
  issued: IssuedRemoteTokenDTO | null;
  copiedField: 'token' | 'url' | null;
  error: string | null;
}

type RemoteUIAction =
  | { type: 'patch'; patch: Partial<RemoteUIState> }
  | { type: 'set_issued'; issued: IssuedRemoteTokenDTO | null };

function remoteUIReducer(state: RemoteUIState, action: RemoteUIAction): RemoteUIState {
  switch (action.type) {
    case 'patch':
      return { ...state, ...action.patch };
    case 'set_issued':
      return { ...state, issued: action.issued, error: null };
    default:
      return state;
  }
}

export function RemoteAccessPanel({
  transport = null,
  mockStatus,
  embeddedInSettings = false,
}: RemoteAccessPanelProps) {
  const isLive = Boolean(transport);
  const statusQuery = useRemoteStatus(transport);
  const mutations = useRemoteMutations(transport);

  const [ui, dispatch] = useReducer(remoteUIReducer, {
    deviceLabel: 'My Phone (PWA)',
    portDraft: '47821',
    issued: null,
    copiedField: null,
    error: null,
  });

  const status: RemoteStatusDTO = statusQuery.data ??
    mockStatus ?? {
      config: {
        enabled: false,
        transport: 'tailscale0',
        port: 47821,
        hostname: 'conduit',
        require_device_token: true,
      },
      running: false,
      tailscale: { available: false },
      active_sessions: [],
      machines: [],
    };

  const handleToggleEnabled = async (enabled: boolean) => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      const port = Number.parseInt(ui.portDraft, 10) || status.config.port || 47821;
      await mutations.updateConfig.mutateAsync({
        enabled,
        transport: status.config.transport,
        port,
      });
      if (!enabled) {
        dispatch({ type: 'set_issued', issued: null });
      }
    } catch (err) {
      dispatch({
        type: 'patch',
        patch: { error: err instanceof Error ? err.message : String(err) },
      });
    }
  };

  const handleChangeTransport = async (transportMode: RemoteTransportMode) => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      await mutations.updateConfig.mutateAsync({
        enabled: status.config.enabled,
        transport: transportMode,
      });
    } catch (err) {
      dispatch({
        type: 'patch',
        patch: { error: err instanceof Error ? err.message : String(err) },
      });
    }
  };

  const handleIssueToken = async () => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      const issued = await mutations.issueToken.mutateAsync(ui.deviceLabel);
      dispatch({ type: 'set_issued', issued });
    } catch (err) {
      dispatch({
        type: 'patch',
        patch: { error: err instanceof Error ? err.message : String(err) },
      });
    }
  };

  const handleCopy = async (text: string, field: 'token' | 'url') => {
    try {
      await navigator.clipboard.writeText(text);
      dispatch({ type: 'patch', patch: { copiedField: field } });
      window.setTimeout(() => dispatch({ type: 'patch', patch: { copiedField: null } }), 1800);
    } catch {
      // Clipboard unavailable in test/restricted contexts.
    }
  };

  return (
    <div
      className={
        embeddedInSettings
          ? 'space-y-4'
          : 'flex h-full flex-col overflow-y-auto bg-background text-foreground p-4 sm:p-6'
      }
    >
      <div className={embeddedInSettings ? 'space-y-4' : 'mx-auto w-full max-w-3xl space-y-4'}>
        {!embeddedInSettings && (
          <div className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <Globe className="h-4 w-4 text-sky-400" />
              <div>
                <h1 className="text-sm font-semibold">Tailscale Remote & Mobile PWA</h1>
                <p className="text-[11.5px] text-muted-foreground">
                  Access chats, approvals, Pause Bots, Kanban & PR merge from your phone over Tailscale — zero cloud server.
                </p>
              </div>
            </div>
            {isLive && (
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="Refresh remote status"
                onClick={() => void statusQuery.refetch()}
              >
                <RefreshCw className={statusQuery.isFetching ? 'h-3.5 w-3.5 animate-spin' : 'h-3.5 w-3.5'} />
              </Button>
            )}
          </div>
        )}

        {(ui.error || status.warning) && (
          <div className="flex items-start gap-2 rounded-xl border border-destructive/40 bg-destructive/10 px-3.5 py-2.5 text-xs text-destructive">
            <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{ui.error || status.warning}</span>
          </div>
        )}

        {/* Status & Enable Card */}
        <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-foreground">Enable Tailscale Remote Listener</span>
                <Badge variant={status.running ? 'success' : 'secondary'} className="text-[10px]">
                  {status.running ? 'Listening' : 'Disabled'}
                </Badge>
              </div>
              <p className="mt-0.5 text-[11px] text-muted-foreground">
                Off by default. Turning off immediately disconnects all remote sessions and closes the listener.
              </p>
            </div>
            <Switch
              checked={status.config.enabled}
              disabled={mutations.updateConfig.isPending}
              onCheckedChange={(v) => void handleToggleEnabled(v)}
              aria-label="Enable Tailscale listener"
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <div className="text-xs font-medium text-foreground">Tailscale Host Interface</div>
              <div className="mt-0.5 text-[11px] font-mono text-muted-foreground">
                {status.tailscale.available
                  ? `${status.tailscale.dns_name || status.tailscale.ipv4}${status.tailscale.ipv4 ? ` (${status.tailscale.ipv4})` : ''}`
                  : 'Tailscale interface not detected (start Tailscale on this machine)'}
              </div>
            </div>
            <Badge variant={status.tailscale.available ? 'outline' : 'secondary'} className="text-[10px]">
              {status.tailscale.available ? (
                <>
                  <ShieldCheck className="h-3 w-3 text-emerald-400" /> Tailnet Ready
                </>
              ) : (
                'Not Detected'
              )}
            </Badge>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <div className="text-xs font-medium text-foreground">Transport & Port</div>
              <p className="text-[11px] text-muted-foreground">
                Binds strictly to Tailscale CGNAT (100.64.0.0/10) — never 0.0.0.0.
              </p>
            </div>
            <div className="flex items-center gap-2">
              <Select
                value={status.config.transport === 'loopback_test' ? 'tailscale0' : status.config.transport}
                onValueChange={(v) => void handleChangeTransport(v as RemoteTransportMode)}
              >
                <SelectTrigger className="w-36 h-8 text-xs" aria-label="Tailscale transport">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="tailscale0">tailscale0 bind</SelectItem>
                  <SelectItem value="tsnet">tsnet (MagicDNS)</SelectItem>
                </SelectContent>
              </Select>
              <Input
                type="number"
                min={1024}
                max={65535}
                value={ui.portDraft}
                onChange={(e) => dispatch({ type: 'patch', patch: { portDraft: e.target.value } })}
                aria-label="Remote port"
                className="w-24 h-8 text-xs font-mono"
              />
            </div>
          </div>

          {status.running && status.access_url && (
            <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 bg-emerald-500/5">
              <div className="min-w-0">
                <div className="text-[11px] font-medium text-emerald-400">Mobile PWA URL</div>
                <div className="font-mono text-xs text-foreground truncate">{status.access_url}</div>
              </div>
              <Button
                size="sm"
                variant="outline"
                onClick={() => void handleCopy(status.access_url!, 'url')}
              >
                {ui.copiedField === 'url' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                <span>Copy URL</span>
              </Button>
            </div>
          )}
        </div>

        {/* Device Pairing Token Generator */}
        <div className="rounded-xl border border-border bg-card p-4 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Smartphone className="h-4 w-4 text-violet-400" />
              <span className="text-xs font-semibold">Pair Mobile Device</span>
            </div>
            <Badge variant="outline" className="text-[10px]">
              HttpOnly Cookie · Constant-Time Token
            </Badge>
          </div>
          <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
            <Input
              value={ui.deviceLabel}
              onChange={(e) => dispatch({ type: 'patch', patch: { deviceLabel: e.target.value } })}
              placeholder="Device label (e.g. iPhone Safari)"
              aria-label="Device label"
              className="h-8 text-xs flex-1"
            />
            <Button
              size="sm"
              disabled={!isLive || mutations.issueToken.isPending}
              onClick={() => void handleIssueToken()}
            >
              {mutations.issueToken.isPending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <KeyRound className="h-3.5 w-3.5" />
              )}
              <span>Generate Pairing Token</span>
            </Button>
          </div>

          {ui.issued && (
            <div className="rounded-lg border border-violet-500/35 bg-violet-500/10 p-3 space-y-2 text-xs">
              <div className="font-medium text-violet-200">
                One-time pairing token for {ui.issued.session.label} (shown once):
              </div>
              <div className="flex items-center gap-2">
                <code className="flex-1 truncate rounded bg-background/80 px-2 py-1 font-mono text-[11px]">
                  {ui.issued.pairing_url || ui.issued.token}
                </code>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() =>
                    void handleCopy(ui.issued!.pairing_url || ui.issued!.token, 'token')
                  }
                >
                  {ui.copiedField === 'token' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  <span>Copy</span>
                </Button>
              </div>
            </div>
          )}
        </div>

        {/* Active Remote Sessions */}
        <div className="rounded-xl border border-border bg-card p-4 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold">
              Active Remote Sessions ({status.active_sessions.length})
            </span>
            {isLive && status.active_sessions.length > 0 && (
              <Button
                size="sm"
                variant="destructive"
                disabled={mutations.revokeAll.isPending}
                onClick={() => mutations.revokeAll.mutate()}
              >
                <LogOut className="h-3.5 w-3.5" />
                <span>Disconnect All</span>
              </Button>
            )}
          </div>
          {status.active_sessions.length === 0 ? (
            <p className="text-[11.5px] text-muted-foreground">No active paired remote devices.</p>
          ) : (
            <div className="divide-y divide-border/70">
              {status.active_sessions.map((sess) => (
                <div key={sess.id} className="flex items-center justify-between gap-3 py-2">
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-foreground">{sess.label}</div>
                    <div className="font-mono text-[10.5px] text-muted-foreground truncate">
                      {sess.token_preview}
                      {sess.remote_addr ? ` · ${sess.remote_addr}` : ''}
                      {sess.tailscale_user ? ` · ${sess.tailscale_user}` : ''}
                    </div>
                  </div>
                  {isLive && (
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={`Revoke ${sess.label}`}
                      onClick={() => mutations.revokeSession.mutate(sess.id)}
                      className="text-muted-foreground hover:text-destructive"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Stage-2 Multi-Machine Readiness */}
        <div className="rounded-xl border border-border bg-card p-4 space-y-2.5">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2">
              <Laptop className="h-4 w-4 text-muted-foreground" />
              <span className="text-xs font-semibold">Connected Machines</span>
            </div>
            <Badge variant="secondary" className="text-[10px]">
              Stage-2 Multi-Machine Ready
            </Badge>
          </div>
          {status.machines.map((m) => (
            <div key={m.machine_id} className="flex items-center justify-between gap-2 text-xs py-1">
              <div className="min-w-0">
                <span className="font-medium text-foreground">{m.name}</span>
                {m.self && (
                  <Badge variant="outline" className="ml-2 text-[9.5px]">
                    This Machine
                  </Badge>
                )}
                {m.endpoint && (
                  <div className="font-mono text-[10.5px] text-muted-foreground truncate">
                    {m.endpoint}
                  </div>
                )}
              </div>
              <Badge variant={m.online ? 'success' : 'secondary'} className="text-[10px]">
                {m.online ? 'Online' : 'Offline'}
              </Badge>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
