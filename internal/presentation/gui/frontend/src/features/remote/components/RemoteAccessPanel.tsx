import { useReducer } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  Cloud,
  Copy,
  Globe,
  HelpCircle,
  KeyRound,
  Laptop,
  Loader2,
  Lock,
  LogOut,
  QrCode,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Smartphone,
  Trash2,
  Wifi,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import type { DaemonTransport } from '@/shared/api/http';
import { openExternalURL } from '@/shared/lib/openExternal';
import { useRemoteStatus } from '../api/queries';
import { useRemoteMutations } from '../api/commands';
import type {
  IssuedRemoteTokenDTO,
  RemoteProviderID,
  RemoteStatusDTO,
  RemoteTransportMode,
} from '../api/types';
import { PairingQRCode } from './PairingQRCode';

export interface RemoteAccessPanelProps {
  transport?: DaemonTransport | null;
  mockStatus?: RemoteStatusDTO;
  initialIssuedToken?: IssuedRemoteTokenDTO | null;
  embeddedInSettings?: boolean;
}

interface RemoteUIState {
  deviceLabel: string;
  portDraft: string;
  lanIPDraft: string;
  cfHostnameDraft: string;
  cfTokenDraft: string;
  issued: IssuedRemoteTokenDTO | null;
  copiedField: 'token' | 'url' | 'brew' | 'cf_brew' | 'serve_url' | null;
  showAccessQR: boolean;
  qrHostMode: 'auto' | 'ip' | 'dns';
  setupGuideOverride: boolean | null;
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
  initialIssuedToken = null,
  embeddedInSettings = false,
}: RemoteAccessPanelProps) {
  const isLive = Boolean(transport);
  const statusQuery = useRemoteStatus(transport);
  const mutations = useRemoteMutations(transport);

  const [ui, dispatch] = useReducer(remoteUIReducer, {
    deviceLabel: 'My Phone (PWA)',
    portDraft: '47821',
    lanIPDraft: '',
    cfHostnameDraft: '',
    cfTokenDraft: '',
    issued: initialIssuedToken,
    copiedField: null,
    showAccessQR: false,
    qrHostMode: 'auto',
    setupGuideOverride: null,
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

  const activeProvider: RemoteProviderID =
    status.active_provider ??
    (status.config.transport === 'lan'
      ? 'lan'
      : status.config.transport === 'cloudflare'
        ? 'cloudflare'
        : 'tailscale');

  const lanInfo = status.lan ?? { available: false };
  const cfInfo = status.cloudflare ?? { available: false };
  const cfMode = status.config.cloudflare_mode ?? cfInfo.tunnel_mode ?? 'quick';

  const handleToggleEnabled = async (enabled: boolean) => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      const port = Number.parseInt(ui.portDraft, 10) || status.config.port || 47821;
      await mutations.updateConfig.mutateAsync({
        enabled,
        transport: status.config.transport,
        port,
        enable_https: status.config.enable_https,
        lan_bind_ip: ui.lanIPDraft || status.config.lan_bind_ip || undefined,
        cloudflare_mode: cfMode,
        cloudflare_hostname: ui.cfHostnameDraft || status.config.cloudflare_hostname || undefined,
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

  const handleSelectProvider = async (providerId: RemoteProviderID) => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    const nextTransport: RemoteTransportMode =
      providerId === 'lan'
        ? 'lan'
        : providerId === 'cloudflare'
          ? 'cloudflare'
          : 'tailscale0';
    try {
      await mutations.updateConfig.mutateAsync({
        enabled: status.config.enabled,
        transport: nextTransport,
      });
    } catch (err) {
      dispatch({
        type: 'patch',
        patch: { error: err instanceof Error ? err.message : String(err) },
      });
    }
  };

  const handleChangeCloudflareMode = async (mode: 'quick' | 'named') => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      await mutations.updateConfig.mutateAsync({
        enabled: status.config.enabled && mode === 'quick',
        transport: 'cloudflare',
        cloudflare_mode: mode,
        cloudflare_hostname: ui.cfHostnameDraft || status.config.cloudflare_hostname || undefined,
      });
    } catch (err) {
      dispatch({
        type: 'patch',
        patch: { error: err instanceof Error ? err.message : String(err) },
      });
    }
  };

  const handleSaveNamedTunnel = async () => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      await mutations.updateConfig.mutateAsync({
        enabled: status.config.enabled,
        transport: 'cloudflare',
        cloudflare_mode: 'named',
        cloudflare_hostname: ui.cfHostnameDraft || status.config.cloudflare_hostname || undefined,
        cloudflare_tunnel_token: ui.cfTokenDraft.trim() || undefined,
      });
      dispatch({ type: 'patch', patch: { cfTokenDraft: '' } });
    } catch (err) {
      dispatch({
        type: 'patch',
        patch: { error: err instanceof Error ? err.message : String(err) },
      });
    }
  };

  const handleToggleHTTPS = async (enableHTTPS: boolean) => {
    dispatch({ type: 'patch', patch: { error: null } });
    if (!isLive) return;
    try {
      const port = Number.parseInt(ui.portDraft, 10) || status.config.port || 47821;
      await mutations.updateConfig.mutateAsync({
        enabled: status.config.enabled,
        transport: status.config.transport,
        port,
        enable_https: enableHTTPS,
      });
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

  const handleCopy = async (text: string, field: 'token' | 'url' | 'brew' | 'cf_brew' | 'serve_url') => {
    try {
      await navigator.clipboard.writeText(text);
      dispatch({ type: 'patch', patch: { copiedField: field } });
      window.setTimeout(() => dispatch({ type: 'patch', patch: { copiedField: null } }), 1800);
    } catch {
      // Clipboard unavailable in test/restricted contexts.
    }
  };

  const activeProviderReady =
    activeProvider === 'lan'
      ? lanInfo.available
      : activeProvider === 'cloudflare'
        ? cfInfo.available
        : status.tailscale.available;

  const setupGuideOpen = ui.setupGuideOverride ?? (!activeProviderReady || !status.running);
  const completedSteps =
    (activeProviderReady ? 1 : 0) +
    (status.running ? 1 : 0) +
    (status.active_sessions.length > 0 ? 1 : 0);

  // Build both direct Tailscale IP URL (immune to Android Chrome Secure DNS NXDOMAIN)
  // and MagicDNS / Tailscale Serve HTTPS URL (required for full-screen PWA "Install app").
  // For LAN and Cloudflare, status.access_url is already the exact target endpoint.
  const portMatch = status.access_url?.match(/:(\d+)(?:\/|$)/);
  const activePort = portMatch ? portMatch[1] : String(status.config.port || 47821);
  const ipBaseUrl =
    activeProvider === 'tailscale' && status.tailscale.ipv4
      ? `http://${status.tailscale.ipv4}:${activePort}`
      : null;
  const dnsBaseUrl =
    activeProvider === 'tailscale'
      ? status.https_url ||
        (status.tailscale.dns_name ? `http://${status.tailscale.dns_name}:${activePort}` : null)
      : null;
  const effectiveHostMode: 'ip' | 'dns' =
    ui.qrHostMode === 'auto' ? (status.https_url ? 'dns' : 'ip') : ui.qrHostMode;
  const preferredAccessUrl =
    activeProvider === 'tailscale'
      ? (effectiveHostMode === 'ip' ? ipBaseUrl : dnsBaseUrl) || status.access_url || ipBaseUrl || ''
      : status.access_url || '';
  const hasBothHostModes = Boolean(ipBaseUrl && dnsBaseUrl);
  const effectivePairingUrl = ui.issued
    ? status.running && preferredAccessUrl
      ? `${preferredAccessUrl}/#pair=${ui.issued.token}`
      : ui.issued.pairing_url || ''
    : '';
  const issuedQrValue = ui.issued ? effectivePairingUrl || ui.issued.token : '';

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

        {status.https_warning && (
          <div className="flex items-start gap-2 rounded-xl border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-200">
            <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />
            <div className="space-y-1.5 min-w-0">
              <div className="font-medium">Tailscale HTTPS Serve needs one-time setup</div>
              <p className="text-[11px] leading-relaxed text-amber-100/90 break-words whitespace-pre-wrap">
                {status.https_warning}
              </p>
              {(() => {
                const match = status.https_warning.match(/https:\/\/login\.tailscale\.com\/\S+/);
                if (!match) return null;
                const enableURL = match[0];
                return (
                  <div className="flex flex-wrap items-center gap-2 pt-0.5">
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      onClick={() => openExternalURL(enableURL)}
                      className="h-7 bg-amber-500/20 text-amber-200 hover:bg-amber-500/30 border border-amber-500/35"
                    >
                      Open Tailscale Serve Enablement Page →
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      onClick={() => void handleCopy(enableURL, 'serve_url')}
                      className="h-7 text-amber-200/90 hover:text-amber-100"
                    >
                      {ui.copiedField === 'serve_url' ? (
                        <Check className="h-3.5 w-3.5" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      <span>{ui.copiedField === 'serve_url' ? 'Copied' : 'Copy link'}</span>
                    </Button>
                  </div>
                );
              })()}
            </div>
          </div>
        )}

        {/* Collapsible Setup Instructions */}
        <div className="rounded-xl border border-border bg-card overflow-hidden">
          <button
            type="button"
            onClick={() =>
              dispatch({ type: 'patch', patch: { setupGuideOverride: !setupGuideOpen } })
            }
            aria-expanded={setupGuideOpen}
            className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition-colors hover:bg-accent/40"
          >
            <div className="flex items-center gap-2 min-w-0">
              <HelpCircle className="h-4 w-4 shrink-0 text-sky-400" />
              <span className="text-xs font-semibold text-foreground">
                How to set up & connect your phone
              </span>
              <Badge
                variant={completedSteps === 3 ? 'success' : 'secondary'}
                className="text-[10px]"
              >
                {completedSteps}/3 ready
              </Badge>
            </div>
            {setupGuideOpen ? (
              <ChevronDown className="h-4 w-4 shrink-0 text-muted-foreground" />
            ) : (
              <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground" />
            )}
          </button>

          {setupGuideOpen && (
            <div className="border-t border-border/70 px-4 py-3.5 space-y-3 text-xs">
              <ol className="space-y-2.5">
                <li className="flex items-start gap-2.5">
                  <span
                    className={
                      status.tailscale.available
                        ? 'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/20 text-[10.5px] font-semibold text-emerald-400'
                        : 'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-secondary text-[10.5px] font-semibold text-foreground'
                    }
                  >
                    {status.tailscale.available ? <Check className="h-3 w-3" /> : '1'}
                  </span>
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="font-medium text-foreground">
                      Install & sign in to Tailscale on this machine and your phone
                    </div>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      Install the Tailscale app from{' '}
                      <span className="font-mono text-foreground">tailscale.com/download</span> (macOS,
                      Windows, Linux, iOS, Android) and sign in to the same tailnet on both devices.
                      Once Tailscale is running, click the refresh button above.
                    </p>
                    {!status.tailscale.available && (
                      <div className="flex items-center gap-2 pt-0.5">
                        <code className="rounded bg-background/80 border border-border/60 px-2 py-1 font-mono text-[10.5px] text-foreground">
                          brew install --cask tailscale
                        </code>
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-6 px-2 text-[11px]"
                          onClick={() =>
                            void handleCopy('brew install --cask tailscale', 'brew')
                          }
                        >
                          {ui.copiedField === 'brew' ? (
                            <Check className="h-3 w-3 text-emerald-400" />
                          ) : (
                            <Copy className="h-3 w-3" />
                          )}
                          <span>{ui.copiedField === 'brew' ? 'Copied' : 'Copy'}</span>
                        </Button>
                      </div>
                    )}
                  </div>
                </li>

                <li className="flex items-start gap-2.5">
                  <span
                    className={
                      status.running
                        ? 'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/20 text-[10.5px] font-semibold text-emerald-400'
                        : 'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-secondary text-[10.5px] font-semibold text-foreground'
                    }
                  >
                    {status.running ? <Check className="h-3 w-3" /> : '2'}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-foreground">
                      Turn on Enable Tailscale Remote Listener below
                    </div>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      Conduit detects your <span className="font-mono">100.x.x.x</span> Tailscale
                      interface and binds strictly to it (never <span className="font-mono">0.0.0.0</span>{' '}
                      or public Wi-Fi).
                    </p>
                  </div>
                </li>

                <li className="flex items-start gap-2.5">
                  <span
                    className={
                      status.active_sessions.length > 0
                        ? 'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/20 text-[10.5px] font-semibold text-emerald-400'
                        : 'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-secondary text-[10.5px] font-semibold text-foreground'
                    }
                  >
                    {status.active_sessions.length > 0 ? <Check className="h-3 w-3" /> : '3'}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-foreground">
                      Generate a Pairing Token & scan the QR code on your phone
                    </div>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      Make sure Tailscale is enabled on your phone, click{' '}
                      <span className="text-foreground font-medium">Generate Pairing Token</span>, and
                      scan the QR code with your camera to open and auto-pair Conduit in one step.
                    </p>
                  </div>
                </li>

                <li className="flex items-start gap-2.5">
                  <span className="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-secondary text-[10.5px] font-semibold text-muted-foreground">
                    4
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-foreground">
                      Add to Home Screen (optional Mobile PWA)
                    </div>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      In iOS Safari or Android Chrome, tap{' '}
                      <span className="text-foreground font-medium">Share → Add to Home Screen</span>{' '}
                      to launch Conduit full-screen like a native app.
                    </p>
                  </div>
                </li>
              </ol>
            </div>
          )}
        </div>

        {/* Provider Strategy Selector (Tailscale / Local Wi-Fi LAN / Cloudflare Tunnel) */}
        <div
          role="radiogroup"
          aria-label="Remote access provider"
          className="grid grid-cols-1 gap-2 sm:grid-cols-3"
        >
          {(
            [
              {
                id: 'tailscale' as const,
                label: 'Tailscale',
                subtitle: 'Private mesh VPN · anywhere',
                ready: status.tailscale.available,
                detail: status.tailscale.dns_name || status.tailscale.ipv4 || 'Not detected',
                icon: ShieldCheck,
                accent: 'text-emerald-400',
              },
              {
                id: 'lan' as const,
                label: 'Local Wi-Fi (LAN)',
                subtitle: 'Same network · zero setup',
                ready: lanInfo.available,
                detail: lanInfo.ipv4
                  ? `${lanInfo.ipv4}${lanInfo.interface_name ? ` (${lanInfo.interface_name})` : ''}`
                  : 'No LAN IP',
                icon: Wifi,
                accent: 'text-sky-400',
              },
              {
                id: 'cloudflare' as const,
                label: 'Cloudflare Tunnel',
                subtitle: '$0 HTTPS · 4G/5G & Install App',
                ready: cfInfo.available,
                detail: cfInfo.available
                  ? cfInfo.version
                    ? `cloudflared ${cfInfo.version}`
                    : 'cloudflared ready'
                  : 'Install cloudflared',
                icon: Cloud,
                accent: 'text-amber-400',
              },
            ] as const
          ).map((item) => {
            const Icon = item.icon;
            const selected = activeProvider === item.id;
            return (
              <button
                key={item.id}
                type="button"
                role="radio"
                aria-checked={selected}
                disabled={mutations.updateConfig.isPending}
                onClick={() => void handleSelectProvider(item.id)}
                className={
                  selected
                    ? 'flex flex-col items-start gap-1 rounded-xl border border-primary/60 bg-primary/10 p-3 text-left transition-colors cursor-pointer'
                    : 'flex flex-col items-start gap-1 rounded-xl border border-border bg-card p-3 text-left hover:border-border/80 hover:bg-accent/40 transition-colors cursor-pointer'
                }
              >
                <div className="flex w-full items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground">
                    <Icon className={`h-3.5 w-3.5 ${item.accent}`} />
                    {item.label}
                  </span>
                  <span
                    className={
                      item.ready
                        ? 'h-2 w-2 rounded-full bg-emerald-400'
                        : 'h-2 w-2 rounded-full bg-muted-foreground/40'
                    }
                    title={item.ready ? 'Ready' : 'Not detected'}
                  />
                </div>
                <span className="text-[10.5px] text-muted-foreground">{item.subtitle}</span>
                <span className="font-mono text-[10px] text-muted-foreground/85 truncate w-full">
                  {item.detail}
                </span>
              </button>
            );
          })}
        </div>

        {/* Status & Enable Card */}
        <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-foreground">
                  {activeProvider === 'lan'
                    ? 'Enable Local Wi-Fi (LAN) Listener'
                    : activeProvider === 'cloudflare'
                      ? 'Enable Cloudflare Tunnel'
                      : 'Enable Tailscale Remote Listener'}
                </span>
                <Badge variant={status.running ? 'success' : 'secondary'} className="text-[10px]">
                  {status.running ? 'Listening' : 'Disabled'}
                </Badge>
                {status.running && (status.is_https || status.https_url) && (
                  <Badge variant="outline" className="text-[10px] border-emerald-500/40 text-emerald-300">
                    HTTPS
                  </Badge>
                )}
              </div>
              <p className="mt-0.5 text-[11px] text-muted-foreground">
                Off by default. Turning off immediately disconnects all remote sessions, closes the listener, and stops any tunnel process.
              </p>
            </div>
            <Switch
              checked={status.config.enabled}
              disabled={mutations.updateConfig.isPending}
              onCheckedChange={(v) => void handleToggleEnabled(v)}
              aria-label={
                activeProvider === 'lan'
                  ? 'Enable LAN listener'
                  : activeProvider === 'cloudflare'
                    ? 'Enable Cloudflare Tunnel'
                    : 'Enable Tailscale listener'
              }
            />
          </div>

          {activeProvider === 'tailscale' && (
            <>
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

              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <Lock className="h-3.5 w-3.5 text-emerald-400 shrink-0" />
                    <span className="text-xs font-medium text-foreground">
                      HTTPS via Tailscale Serve (Install as Mobile App)
                    </span>
                    {status.https_url && (
                      <Badge variant="success" className="text-[10px]">
                        HTTPS Active
                      </Badge>
                    )}
                  </div>
                  <p className="mt-0.5 text-[11px] text-muted-foreground">
                    Terminates valid Tailscale TLS on port 443 so Android Chrome & iOS Safari can install
                    Conduit as a full-screen standalone app (requires HTTPS Certificates enabled in Tailscale DNS).
                  </p>
                </div>
                <Switch
                  checked={Boolean(status.config.enable_https)}
                  disabled={mutations.updateConfig.isPending || !status.tailscale.available}
                  onCheckedChange={(v) => void handleToggleHTTPS(v)}
                  aria-label="Enable HTTPS via Tailscale Serve"
                />
              </div>
            </>
          )}

          {activeProvider === 'lan' && (
            <>
              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Private LAN Interface & Port</div>
                  <p className="mt-0.5 text-[11px] text-muted-foreground">
                    Binds strictly to RFC 1918 / ULA private LAN addresses (192.168/16, 10/8, 172.16/12) — refuses 0.0.0.0 and public IPs.
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  {(lanInfo.addresses?.length ?? 0) > 1 ? (
                    <Select
                      value={ui.lanIPDraft || status.config.lan_bind_ip || lanInfo.ipv4 || ''}
                      onValueChange={(v) => dispatch({ type: 'patch', patch: { lanIPDraft: v } })}
                    >
                      <SelectTrigger className="w-40 h-8 text-xs font-mono" aria-label="LAN bind IP">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {(lanInfo.addresses ?? []).map((ip) => (
                          <SelectItem key={ip} value={ip}>
                            {ip}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ) : (
                    <Badge variant="outline" className="font-mono text-[10.5px]">
                      {lanInfo.ipv4 || lanInfo.ipv6 || 'No private LAN IP'}
                    </Badge>
                  )}
                  <Input
                    type="number"
                    min={1024}
                    max={65535}
                    value={ui.portDraft}
                    onChange={(e) => dispatch({ type: 'patch', patch: { portDraft: e.target.value } })}
                    aria-label="LAN port"
                    className="w-24 h-8 text-xs font-mono"
                  />
                </div>
              </div>
              <div className="px-4 py-2.5 text-[11px] text-muted-foreground bg-sky-500/5">
                Same home/office Wi-Fi only · Zero third-party accounts · Protected by Conduit pairing tokens &amp; rate limiting.
              </div>
            </>
          )}

          {activeProvider === 'cloudflare' && (
            <>
              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-medium text-foreground">cloudflared CLI</span>
                    <Badge variant={cfInfo.available ? 'outline' : 'secondary'} className="text-[10px]">
                      {cfInfo.available ? cfInfo.version || 'Installed' : 'Not Installed'}
                    </Badge>
                  </div>
                  {!cfInfo.available ? (
                    <div className="flex items-center gap-2 pt-0.5">
                      <code className="rounded bg-background/80 border border-border/60 px-2 py-1 font-mono text-[10.5px] text-foreground">
                        brew install cloudflared
                      </code>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-6 px-2 text-[11px]"
                        onClick={() => void handleCopy('brew install cloudflared', 'cf_brew')}
                      >
                        {ui.copiedField === 'cf_brew' ? (
                          <Check className="h-3 w-3 text-emerald-400" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        <span>{ui.copiedField === 'cf_brew' ? 'Copied' : 'Copy'}</span>
                      </Button>
                    </div>
                  ) : (
                    <p className="text-[11px] text-muted-foreground">
                      Upstream binds strictly to loopback <span className="font-mono">127.0.0.1</span>; child process terminates immediately when disabled.
                    </p>
                  )}
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-foreground">Tunnel Mode</div>
                  <p className="text-[11px] text-muted-foreground">
                    Quick Tunnel gives instant $0 HTTPS (<span className="font-mono">*.trycloudflare.com</span>); Named Tunnel uses your own domain.
                  </p>
                </div>
                <div
                  role="radiogroup"
                  aria-label="Cloudflare tunnel mode"
                  className="inline-flex rounded-md border border-border bg-background/70 p-0.5 text-[11px]"
                >
                  <button
                    type="button"
                    role="radio"
                    aria-checked={cfMode === 'quick'}
                    onClick={() => void handleChangeCloudflareMode('quick')}
                    className={
                      cfMode === 'quick'
                        ? 'rounded px-2.5 py-1 bg-accent text-foreground font-medium cursor-pointer'
                        : 'rounded px-2.5 py-1 text-muted-foreground hover:text-foreground cursor-pointer'
                    }
                  >
                    Quick Tunnel ($0)
                  </button>
                  <button
                    type="button"
                    role="radio"
                    aria-checked={cfMode === 'named'}
                    onClick={() => void handleChangeCloudflareMode('named')}
                    className={
                      cfMode === 'named'
                        ? 'rounded px-2.5 py-1 bg-accent text-foreground font-medium cursor-pointer'
                        : 'rounded px-2.5 py-1 text-muted-foreground hover:text-foreground cursor-pointer'
                    }
                  >
                    Named Tunnel
                  </button>
                </div>
              </div>

              {cfMode === 'named' && (
                <div className="px-4 py-3 space-y-2 bg-background/40">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-medium text-foreground">Named Tunnel Domain &amp; Keychain Token</span>
                    {cfInfo.named_configured && (
                      <Badge variant="success" className="text-[10px]">
                        <Lock className="h-2.5 w-2.5" /> Token in Keychain
                      </Badge>
                    )}
                  </div>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <Input
                      value={ui.cfHostnameDraft || status.config.cloudflare_hostname || ''}
                      onChange={(e) => dispatch({ type: 'patch', patch: { cfHostnameDraft: e.target.value } })}
                      placeholder="conduit.yourdomain.com"
                      aria-label="Cloudflare tunnel hostname"
                      className="h-8 text-xs font-mono"
                    />
                    <Input
                      type="password"
                      autoComplete="off"
                      value={ui.cfTokenDraft}
                      onChange={(e) => dispatch({ type: 'patch', patch: { cfTokenDraft: e.target.value } })}
                      placeholder={
                        cfInfo.named_configured
                          ? 'Replace tunnel token (stored in OS Keychain)'
                          : 'Paste Cloudflare tunnel token (OS Keychain)'
                      }
                      aria-label="Cloudflare tunnel token"
                      className="h-8 text-xs font-mono"
                    />
                  </div>
                  <div className="flex items-center justify-between gap-2 text-[10.5px] text-muted-foreground">
                    <span>Passed via TUNNEL_TOKEN env only — never saved to JSON/Turso or CLI args.</span>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={mutations.updateConfig.isPending || (!ui.cfHostnameDraft && !ui.cfTokenDraft)}
                      onClick={() => void handleSaveNamedTunnel()}
                    >
                      Save Named Tunnel
                    </Button>
                  </div>
                </div>
              )}

              <div className="px-4 py-2.5 text-[11px] text-amber-200/90 bg-amber-500/10 flex items-center gap-2">
                <ShieldCheck className="h-3.5 w-3.5 text-amber-400 shrink-0" />
                <span>
                  Public HTTPS endpoint protected by SHA-256 device pairing tokens, HttpOnly Secure cookies, and brute-force rate limiting (5 attempts / 5 min).
                </span>
              </div>
            </>
          )}

          {status.running && status.access_url && (
            <div className="px-4 py-3 bg-emerald-500/5 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="text-[11px] font-medium text-emerald-400">Mobile PWA URL</div>
                  <div className="font-mono text-xs text-foreground truncate">{status.access_url}</div>
                </div>
                <div className="flex items-center gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                      dispatch({ type: 'patch', patch: { showAccessQR: !ui.showAccessQR } })
                    }
                  >
                    <QrCode className="h-3.5 w-3.5" />
                    <span>{ui.showAccessQR ? 'Hide QR' : 'Show QR'}</span>
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void handleCopy(status.access_url!, 'url')}
                  >
                    {ui.copiedField === 'url' ? (
                      <Check className="h-3.5 w-3.5" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                    <span>Copy URL</span>
                  </Button>
                </div>
              </div>
              {ui.showAccessQR && (
                <div className="flex flex-col sm:flex-row items-center gap-4 rounded-lg border border-emerald-500/25 bg-background/60 p-3">
                  <PairingQRCode
                    value={preferredAccessUrl}
                    size={140}
                    label="Mobile PWA URL QR code"
                  />
                  <div className="space-y-2 text-[11.5px] text-muted-foreground">
                    <div className="font-medium text-foreground">Open Conduit PWA on your phone</div>
                    {hasBothHostModes && (
                      <div className="inline-flex rounded-md border border-border bg-card p-0.5 text-[10.5px]">
                        <button
                          type="button"
                          onClick={() => dispatch({ type: 'patch', patch: { qrHostMode: 'ip' } })}
                          className={
                            effectiveHostMode === 'ip'
                              ? 'rounded px-2 py-0.5 bg-accent text-foreground font-medium cursor-pointer'
                              : 'rounded px-2 py-0.5 text-muted-foreground hover:text-foreground cursor-pointer'
                          }
                        >
                          Tailscale IP (HTTP)
                        </button>
                        <button
                          type="button"
                          onClick={() => dispatch({ type: 'patch', patch: { qrHostMode: 'dns' } })}
                          className={
                            effectiveHostMode === 'dns'
                              ? 'rounded px-2 py-0.5 bg-accent text-foreground font-medium cursor-pointer'
                              : 'rounded px-2 py-0.5 text-muted-foreground hover:text-foreground cursor-pointer'
                          }
                        >
                          {status.https_url ? 'HTTPS (Install App)' : 'MagicDNS'}
                        </button>
                      </div>
                    )}
                    <p>
                      Scan with your phone camera while connected to Tailscale, then add to Home Screen.
                      Use <span className="text-foreground font-medium">Generate Pairing Token</span> below
                      for a 1-scan auto-login QR code.
                    </p>
                  </div>
                </div>
              )}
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
            <div className="rounded-lg border border-violet-500/35 bg-violet-500/10 p-3.5 text-xs">
              <div className="flex flex-col sm:flex-row items-center sm:items-start gap-4">
                <PairingQRCode
                  value={issuedQrValue}
                  size={152}
                  label={`Pairing QR code for ${ui.issued.session.label}`}
                  caption={
                    effectivePairingUrl
                      ? 'Scan with phone camera to pair'
                      : 'Enable listener above for a 1-scan link QR'
                  }
                />
                <div className="min-w-0 flex-1 w-full space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="font-medium text-violet-200">
                      One-time pairing code for {ui.issued.session.label} (shown once)
                    </div>
                    {hasBothHostModes && effectivePairingUrl && (
                      <div className="inline-flex rounded-md border border-border bg-background/70 p-0.5 text-[10.5px]">
                        <button
                          type="button"
                          onClick={() => dispatch({ type: 'patch', patch: { qrHostMode: 'ip' } })}
                          className={
                            effectiveHostMode === 'ip'
                              ? 'rounded px-2 py-0.5 bg-accent text-foreground font-medium cursor-pointer'
                              : 'rounded px-2 py-0.5 text-muted-foreground hover:text-foreground cursor-pointer'
                          }
                        >
                          Tailscale IP
                        </button>
                        <button
                          type="button"
                          onClick={() => dispatch({ type: 'patch', patch: { qrHostMode: 'dns' } })}
                          className={
                            effectiveHostMode === 'dns'
                              ? 'rounded px-2 py-0.5 bg-accent text-foreground font-medium cursor-pointer'
                              : 'rounded px-2 py-0.5 text-muted-foreground hover:text-foreground cursor-pointer'
                          }
                        >
                          {status.https_url ? 'HTTPS (Install App)' : 'MagicDNS'}
                        </button>
                      </div>
                    )}
                  </div>
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    {effectivePairingUrl
                      ? 'Scan the QR code on your phone to open Conduit PWA and auto-pair in one step.'
                      : 'Remote listener is currently disabled, so this QR only contains the raw token (not a clickable URL). Enable the listener above and the QR will immediately turn into a 1-scan pairing link.'}
                  </p>
                  <div className="flex items-center gap-2">
                    <code className="flex-1 truncate rounded bg-background/80 px-2 py-1.5 font-mono text-[11px]">
                      {issuedQrValue}
                    </code>
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => void handleCopy(issuedQrValue, 'token')}
                    >
                      {ui.copiedField === 'token' ? (
                        <Check className="h-3.5 w-3.5" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      <span>Copy</span>
                    </Button>
                  </div>
                </div>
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
