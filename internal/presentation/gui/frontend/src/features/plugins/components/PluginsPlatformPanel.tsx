import {
  Activity,
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  ExternalLink,
  Globe,
  KeyRound,
  Loader2,
  Lock,
  Plug,
  Puzzle,
  RefreshCw,
  RotateCw,
  ShieldCheck,
  Trash2,
  Unlink,
  X,
} from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  CredentialDescriptorDTO,
  Locale,
  PluginLifecycleState,
  PluginRuntimeSnapshotDTO,
} from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { HintTooltip } from '@/shared/ui/tooltip';
import { usePluginInstaller } from '../hooks/usePluginInstaller';
import { usePluginsPlatform } from '../hooks/usePluginsPlatform';
import { pluginContributions } from '../model/contributions';
import { PluginAccessSummary } from './PluginAccessSummary';
import { PluginApprovalDialog } from './PluginApprovalDialog';
import { PluginConnections } from './PluginConnections';
import { PluginBuildProblems } from './PluginDevelopmentLogs';
import { PluginInstaller } from './PluginInstaller';
import { PluginSourceDetails } from './PluginSourceDetails';
import { PluginUpdateNote } from './PluginUpdateNote';

export interface PluginsPlatformPanelProps {
  transport: DaemonTransport | null;
  locale?: Locale;
  mode: 'plugins' | 'integrations';
  workspaceRoot?: string;
  initialPlugins?: PluginRuntimeSnapshotDTO[];
  initialCredentials?: CredentialDescriptorDTO[];
  initialBackend?: string;
  onOpenTasksHub?: () => void;
}

const STATE_BADGE: Record<PluginLifecycleState, { label: string; variant: 'success' | 'warning' | 'destructive' | 'secondary' | 'outline' }> = {
  running: { label: 'Running', variant: 'success' },
  ready: { label: 'Manifest Ready', variant: 'outline' },
  sleeping: { label: 'Starts when needed', variant: 'outline' },
  starting: { label: 'Starting', variant: 'warning' },
  degraded: { label: 'Degraded', variant: 'warning' },
  crashed: { label: 'Crashed', variant: 'destructive' },
  stopped: { label: 'Stopped', variant: 'secondary' },
  disabled: { label: 'Disabled', variant: 'secondary' },
  discovered: { label: 'Discovered', variant: 'outline' },
};

export function PluginsPlatformPanel({
  transport,
  locale = 'en',
  mode,
  workspaceRoot,
  initialPlugins,
  initialCredentials,
  initialBackend,
  onOpenTasksHub,
}: PluginsPlatformPanelProps) {
  const {
    state,
    dispatch,
    plugins,
    warnings,
    credentials,
    keychainBackend,
    busy,
    hasDaemon,
    reloadPlugins,
    togglePlugin,
    approving,
    trustPlugin,
    revokePlugin,
    restartPlugin,
    setAgentStarts,
    healthCheckPlugin,
    saveCredential,
    deleteCredential,
    startOAuth,
    cancelOAuth,
  } = usePluginsPlatform({
    transport,
    locale,
    workspaceRoot,
    initialPlugins,
    initialCredentials,
    initialBackend,
  });

  const installer = usePluginInstaller({ transport, locale });

  const showPluginsFirst = mode === 'plugins';
  const text = (key: string, values?: Record<string, string | number>) => t(locale, `plugins.${key}`, values);

  const pluginSource = ({ source, approval }: PluginRuntimeSnapshotDTO) => {
    if (source === 'builtin') return text('partOfConduit');
    if (source === 'dev') return text('dev');
    if (source === 'workspace') return text('fromProject');
    return approval.origin.kind === 'git' ? 'Git' : text('origin.manual');
  };

  const renderPluginsSection = () => (
    <section className="space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Puzzle className="h-3.5 w-3.5 text-sky-400" />
          <h2 className="text-xs font-medium text-muted-foreground">
            Plugins (`plugin.json`) · {plugins.length} discovered
          </h2>
        </div>
        <div className="flex items-center gap-1.5">
          <HintTooltip label="Re-scan ~/.conduit/plugins and workspace plugin.json manifests">
            <Button size="sm" variant="outline" onClick={reloadPlugins} disabled={!hasDaemon || busy}>
              <RefreshCw className="h-3 w-3" />
              <span>Scan plugins</span>
            </Button>
          </HintTooltip>
          {onOpenTasksHub && (
            <Button size="sm" variant="outline" onClick={onOpenTasksHub}>
              <Plug className="h-3.5 w-3.5" />
              <span>Tasks Hub</span>
            </Button>
          )}
        </div>
      </div>

      <PluginInstaller installer={installer} locale={locale} />

      {warnings.length > 0 && (
        <div className="rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200 space-y-1">
          <div className="flex items-center gap-1.5 font-medium">
            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
            <span>Manifest validation warnings ({warnings.length})</span>
          </div>
          {warnings.map((w, i) => (
            <div key={i} className="font-mono text-[10.5px] opacity-90 break-words">
              {w}
            </div>
          ))}
        </div>
      )}

      <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
        {plugins.map((plugin) => {
          const badgeMeta = STATE_BADGE[plugin.state] ?? STATE_BADGE.discovered;
          const expanded = state.selectedPluginId === plugin.id;
          const contributions = pluginContributions(plugin);
          const needsApproval = plugin.approval.kind === 'required';

          return (
            <div key={plugin.id} className="px-4 py-3 space-y-2">
              <div className="flex items-start justify-between gap-3">
                <button
                  type="button"
                  onClick={() => dispatch({ type: 'select_plugin', pluginId: plugin.id })}
                  className="flex min-w-0 flex-1 items-start gap-2 text-left cursor-pointer"
                >
                  {expanded ? (
                    <ChevronDown className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                  ) : (
                    <ChevronRight className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                  )}
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-xs font-semibold text-foreground">{plugin.name}</span>
                      <span className="font-mono text-[10px] text-muted-foreground">v{plugin.version}</span>
                      {needsApproval ? (
                        <Badge variant="warning">{text('needsApproval')}</Badge>
                      ) : (
                        <Badge variant={badgeMeta.variant}>{badgeMeta.label}</Badge>
                      )}
                      {plugin.agent_starts_stopped && plugin.access.permissions?.includes('agents.run') && (
                        <Badge variant="secondary">{text('agents.off')}</Badge>
                      )}
                      {(plugin.writable_connections?.length ?? 0) > 0 && (
                        <Badge variant="warning">
                          {text('canWrite', { names: plugin.writable_connections!.join(', ') })}
                        </Badge>
                      )}
                      {contributions.map(({ kind, count }) => (
                        <Badge key={kind} variant="outline">
                          {text(`adds.${kind}`, { count })}
                        </Badge>
                      ))}
                      {contributions.length === 0 && <Badge variant="outline">{text('adds.nothing')}</Badge>}
                    </div>
                    {plugin.description && (
                      <div className="mt-0.5 text-[11px] text-muted-foreground">{plugin.description}</div>
                    )}
                    <div className="mt-1 flex flex-wrap items-center gap-2 font-mono text-[10px] text-muted-foreground/85">
                      <span>{plugin.id}</span>
                      <span>·</span>
                      <span>{pluginSource(plugin)}</span>
                      {plugin.pid ? (
                        <>
                          <span>·</span>
                          <span>PID {plugin.pid}</span>
                        </>
                      ) : null}
                      {plugin.restart_count > 0 && (
                        <>
                          <span>·</span>
                          <span className="text-amber-300">
                            restarts {plugin.restart_count}/{plugin.max_restarts}
                          </span>
                        </>
                      )}
                    </div>
                  </div>
                </button>

                <div className="flex shrink-0 items-center gap-1.5">
                  {needsApproval && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => dispatch({ type: 'open_approval', plugin })}
                      disabled={!hasDaemon || busy}
                      aria-label={`${text('review')} ${plugin.name}`}
                      className="border-warning/45 text-warning hover:bg-warning/15"
                    >
                      <ShieldCheck className="h-3.5 w-3.5" />
                      <span>{text('review')}</span>
                    </Button>
                  )}
                  {plugin.enabled &&
                    plugin.trusted &&
                    (plugin.manifest.backend?.transport === 'stdio_jsonrpc' ||
                      plugin.manifest.backend?.transport === 'mcp_stdio') && (
                      <>
                        <HintTooltip label="Run isolated plugin health ping">
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => healthCheckPlugin(plugin.id)}
                            disabled={!hasDaemon || busy}
                            aria-label={`Health check ${plugin.name}`}
                          >
                            <Activity className="h-3.5 w-3.5" />
                          </Button>
                        </HintTooltip>
                        <HintTooltip label="Restart isolated plugin host">
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => restartPlugin(plugin.id)}
                            disabled={!hasDaemon || busy}
                            aria-label={`Restart ${plugin.name}`}
                          >
                            <RotateCw className="h-3.5 w-3.5" />
                          </Button>
                        </HintTooltip>
                      </>
                    )}
                  <Switch
                    checked={plugin.enabled}
                    disabled={!hasDaemon || busy || (!plugin.trusted && !plugin.enabled)}
                    onCheckedChange={(checked) => togglePlugin(plugin.id, checked)}
                    aria-label={`Enable ${plugin.name}`}
                  />
                </div>
              </div>

              <PluginUpdateNote
                plugin={plugin}
                locale={locale}
                check={installer.state.checks[plugin.id]}
                disabled={!hasDaemon || busy || installer.busy}
                updating={installer.isRunning('update', plugin.id)}
                onUpdate={() => installer.update(plugin.id)}
                onReview={() => installer.dispatch({ type: 'review_update', plugin })}
                onDiscard={() => installer.dropUpdate(plugin.id)}
              />
              <PluginBuildProblems problems={plugin.development?.problems} locale={locale} />

              {plugin.last_error && (
                <div className="rounded-md border border-rose-500/35 bg-rose-500/10 px-2.5 py-1.5 font-mono text-[10.5px] text-rose-200">
                  {plugin.last_error}
                </div>
              )}

              {expanded && (
                <div className="ml-5 rounded-lg border border-border/80 bg-background/60 p-3 text-[11px] space-y-2">
                  {transport && plugin.trusted && plugin.manifest.backend?.connections && (
                    <PluginConnections
                      transport={transport}
                      plugin={plugin}
                      spec={plugin.manifest.backend.connections}
                      locale={locale}
                    />
                  )}
                  {plugin.trusted && plugin.access.permissions?.includes('agents.run') && (
                    <label className="flex items-start justify-between gap-3">
                      <span>
                        <span className="block font-medium text-foreground">{text('agents.title')}</span>
                        <span className="text-muted-foreground">{text('agents.description')}</span>
                      </span>
                      <Switch
                        checked={!plugin.agent_starts_stopped}
                        disabled={!hasDaemon || busy}
                        onCheckedChange={(allowed) => setAgentStarts(plugin.id, allowed)}
                        aria-label={text('agents.title')}
                      />
                    </label>
                  )}
                  <PluginAccessSummary access={plugin.access} agentTools={plugin.agent_tools} locale={locale} />
                  {plugin.approval.kind === 'approved' && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => dispatch({ type: 'set_revoking', plugin })}
                      disabled={!hasDaemon || busy}
                    >
                      {text('revoke')}
                    </Button>
                  )}
                  <PluginSourceDetails
                    plugin={plugin}
                    transport={transport}
                    locale={locale}
                    disabled={!hasDaemon || busy || installer.busy}
                    onRemove={() => installer.dispatch({ type: 'ask_remove', plugin })}
                  />
                  {!plugin.development && plugin.stderr_tail && plugin.stderr_tail.length > 0 && (
                    <div>
                      <div className="text-[10px] uppercase tracking-wider text-muted-foreground">
                        Redacted Process Output (tail)
                      </div>
                      <pre className="mt-1 max-h-28 overflow-auto rounded bg-black/40 p-2 font-mono text-[10px] text-muted-foreground">
                        {plugin.stderr_tail.join('\n')}
                      </pre>
                    </div>
                  )}
                </div>
              )}
            </div>
          );
        })}

        {plugins.length === 0 && (
          <div className="px-4 py-6 text-center text-xs text-muted-foreground">
            No plugins discovered yet. Drop a `plugin.json` into `~/.conduit/plugins/&lt;name&gt;/`.
          </div>
        )}
      </div>
    </section>
  );

  const renderCredentialsSection = () => (
    <section className="space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <KeyRound className="h-3.5 w-3.5 text-emerald-400" />
          <h2 className="text-xs font-medium text-muted-foreground">
            Browser OAuth, OS Keychain &amp; CLI Sessions
          </h2>
        </div>
        <div className="flex items-center gap-1.5">
          <Button
            size="sm"
            variant="ghost"
            onClick={() => dispatch({ type: 'toggle_custom_oauth' })}
            disabled={!hasDaemon || busy}
            className="h-6 px-2 text-[11px]"
          >
            <Globe className="h-3 w-3" />
            <span>Custom OAuth MCP</span>
          </Button>
          <Badge variant="success" className="gap-1 text-[10px]">
            <Lock className="h-2.5 w-2.5" />
            {keychainBackend}
          </Badge>
        </div>
      </div>

      {state.customOAuthOpen && (
        <form
          className="rounded-xl border border-primary/35 bg-card p-3.5 space-y-2.5"
          onSubmit={(e) => {
            e.preventDefault();
            const provider = state.customProviderDraft.trim().toLowerCase();
            const resourceUrl = state.customResourceUrlDraft.trim();
            if (!provider || !resourceUrl) return;
            startOAuth(provider, { resource_url: resourceUrl });
          }}
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
              <Globe className="h-3.5 w-3.5 text-sky-400" />
              <span>Connect custom OAuth 2.1 MCP server (RFC 7591 DCR + PKCE)</span>
            </div>
            <Button
              size="icon-sm"
              variant="ghost"
              type="button"
              onClick={() => dispatch({ type: 'toggle_custom_oauth' })}
              aria-label="Close custom OAuth form"
            >
              <X className="h-3.5 w-3.5" />
            </Button>
          </div>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            <Input
              value={state.customProviderDraft}
              onChange={(e) => dispatch({ type: 'set_custom_provider', value: e.target.value })}
              placeholder="Provider ID (e.g. notion)"
              aria-label="Custom OAuth provider ID"
              className="h-8 text-xs font-mono"
            />
            <Input
              value={state.customResourceUrlDraft}
              onChange={(e) => dispatch({ type: 'set_custom_resource_url', value: e.target.value })}
              placeholder="https://mcp.example.com"
              aria-label="Custom OAuth MCP resource URL"
              className="h-8 text-xs font-mono sm:col-span-2"
            />
          </div>
          <div className="flex items-center justify-between gap-2 text-[10.5px] text-muted-foreground">
            <span>Auto-discovers `.well-known/oauth-authorization-server` and registers a local loopback PKCE client.</span>
            <Button
              size="sm"
              type="submit"
              disabled={!hasDaemon || busy || !state.customProviderDraft.trim() || !state.customResourceUrlDraft.trim()}
            >
              <ExternalLink className="h-3 w-3" />
              <span>Sign in with Browser</span>
            </Button>
          </div>
        </form>
      )}

      <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
        {credentials.map((cred) => {
          const isEditing = state.editingProvider === cred.provider;
          const isPromptingOAuth = state.oauthPromptProvider === cred.provider;
          const activeFlow =
            state.activeOAuthFlow?.provider === cred.provider &&
            state.activeOAuthFlow?.status === 'pending'
              ? state.activeOAuthFlow
              : null;
          const isStoredInKeychain = cred.source === 'oauth' || cred.source === 'os_keychain';

          return (
            <div key={cred.provider} className="px-4 py-3 space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-xs font-semibold text-foreground">{cred.label}</span>
                    {cred.source === 'oauth' && (
                      <Badge variant="success" className="gap-1 text-[10px]">
                        <Globe className="h-2.5 w-2.5" /> OAuth · Keychain
                      </Badge>
                    )}
                    {cred.source === 'oauth' && cred.oauth_has_refresh && (
                      <Badge variant="outline" className="text-[9.5px] border-emerald-500/35 text-emerald-300">
                        Auto-refresh
                      </Badge>
                    )}
                    {cred.source === 'os_keychain' && (
                      <Badge variant="success" className="gap-1 text-[10px]">
                        <ShieldCheck className="h-2.5 w-2.5" /> Keychain
                      </Badge>
                    )}
                    {cred.source === 'cli_session' && (
                      <Badge variant="outline" className="gap-1 text-[10px] border-sky-500/40 text-sky-300">
                        <CheckCircle2 className="h-2.5 w-2.5" /> Reusing `{cred.cli_tool}` session
                      </Badge>
                    )}
                    {!cred.configured && (
                      <Badge variant="secondary" className="text-[10px]">Not configured</Badge>
                    )}
                    {cred.masked_hint && (
                      <span className="font-mono text-[10.5px] text-muted-foreground">{cred.masked_hint}</span>
                    )}
                  </div>
                  <div className="mt-0.5 text-[11px] text-muted-foreground">{cred.description}</div>
                  {cred.account && (
                    <div className="mt-0.5 font-mono text-[10px] text-muted-foreground/85">
                      Account: {cred.account}
                      {cred.oauth_expires_at ? ` · expires ${new Date(cred.oauth_expires_at).toLocaleString()}` : ''}
                    </div>
                  )}
                  {cred.error && (
                    <div className="mt-1 rounded border border-amber-500/35 bg-amber-500/10 px-2 py-1 font-mono text-[10px] text-amber-200">
                      {cred.error}
                    </div>
                  )}
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  {cred.oauth_supported && !activeFlow && (
                    <Button
                      size="sm"
                      variant={cred.configured ? 'outline' : 'default'}
                      disabled={!hasDaemon || busy}
                      onClick={() => {
                        if (cred.oauth_requires_client_id) {
                          if (isPromptingOAuth) {
                            dispatch({ type: 'close_oauth_prompt' });
                          } else {
                            dispatch({
                              type: 'open_oauth_prompt',
                              provider: cred.provider,
                              resourceUrl: cred.oauth_resource_url ?? (cred.provider === 'gitlab' ? 'https://gitlab.com' : ''),
                            });
                          }
                        } else {
                          startOAuth(cred.provider);
                        }
                      }}
                    >
                      <ExternalLink className="h-3 w-3" />
                      <span>{cred.source === 'oauth' ? 'Reconnect' : 'Sign in with Browser'}</span>
                    </Button>
                  )}

                  <Button
                    size="sm"
                    variant="outline"
                    disabled={!hasDaemon || busy || Boolean(activeFlow)}
                    onClick={() =>
                      isEditing
                        ? dispatch({ type: 'close_credential_editor' })
                        : dispatch({
                            type: 'open_credential_editor',
                            provider: cred.provider,
                            account: cred.account ?? cred.cli_account ?? '',
                          })
                    }
                  >
                    {isEditing
                      ? 'Cancel'
                      : cred.source === 'os_keychain'
                        ? 'Update token'
                        : 'API token'}
                  </Button>

                  {isStoredInKeychain && (
                    <HintTooltip label={`Disconnect ${cred.label} and remove from OS Keychain`}>
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={!hasDaemon || busy}
                        onClick={() => deleteCredential(cred.provider)}
                        aria-label={`Disconnect ${cred.label}`}
                      >
                        {cred.source === 'oauth' ? (
                          <Unlink className="h-3.5 w-3.5 text-rose-400" />
                        ) : (
                          <Trash2 className="h-3.5 w-3.5 text-rose-400" />
                        )}
                      </Button>
                    </HintTooltip>
                  )}
                </div>
              </div>

              {/* Active Browser OAuth / Device Flow Progress Banner */}
              {activeFlow && (
                <div className="rounded-lg border border-sky-500/35 bg-sky-500/10 p-3 space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-xs font-medium text-sky-200">
                      <Loader2 className="h-3.5 w-3.5 animate-spin shrink-0" />
                      <span>
                        {activeFlow.user_code
                          ? `Enter this code on ${cred.label} to finish signing in:`
                          : `Waiting for ${cred.label} sign-in in your browser...`}
                      </span>
                    </div>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => cancelOAuth(activeFlow.flow_id)}
                      className="h-6 px-2 text-[11px] text-sky-200 hover:bg-sky-500/20"
                    >
                      Cancel
                    </Button>
                  </div>

                  {activeFlow.user_code && (
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="rounded-md border border-sky-400/40 bg-background/80 px-3 py-1.5 font-mono text-base font-bold tracking-widest text-foreground select-all">
                        {activeFlow.user_code}
                      </code>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          void navigator.clipboard?.writeText(activeFlow.user_code!);
                          dispatch({ type: 'set_copied_code', flowId: activeFlow.flow_id });
                        }}
                      >
                        {state.copiedCodeFlowId === activeFlow.flow_id ? (
                          <Check className="h-3 w-3 text-emerald-400" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        <span>{state.copiedCodeFlowId === activeFlow.flow_id ? 'Copied' : 'Copy code'}</span>
                      </Button>
                    </div>
                  )}

                  {(activeFlow.authorization_url || activeFlow.verification_uri) && (
                    <div className="flex items-center gap-2 text-[11px]">
                      <a
                        href={activeFlow.verification_uri || activeFlow.authorization_url}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 font-medium text-sky-300 underline underline-offset-2 hover:text-sky-200"
                      >
                        <ExternalLink className="h-3 w-3" />
                        <span>
                          {activeFlow.user_code ? 'Open GitHub verification page' : 'Open browser sign-in page again'}
                        </span>
                      </a>
                    </div>
                  )}
                </div>
              )}

              {/* Inline OAuth Client ID prompt (GitHub Device Flow / GitLab PKCE when no default env client ID is set) */}
              {isPromptingOAuth && !activeFlow && (
                <form
                  className="rounded-lg border border-border/80 bg-background/70 p-3 space-y-2"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!state.oauthClientIdDraft.trim()) return;
                    startOAuth(cred.provider, {
                      client_id: state.oauthClientIdDraft.trim(),
                      resource_url: state.oauthResourceUrlDraft.trim() || undefined,
                    });
                  }}
                >
                  <div className="text-[11px] text-muted-foreground">
                    {cred.provider === 'github'
                      ? 'Enter a public GitHub OAuth App Client ID with Device Flow enabled (no client secret needed), or run `gh auth login` in terminal for automatic session reuse.'
                      : 'Enter a public GitLab OAuth Application Client ID with PKCE enabled (no client secret needed), or run `glab auth login`.'}
                  </div>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <Input
                      value={state.oauthClientIdDraft}
                      onChange={(e) => dispatch({ type: 'set_oauth_client_id', value: e.target.value })}
                      placeholder={`${cred.label} OAuth Client ID`}
                      aria-label={`${cred.label} OAuth Client ID`}
                      className="h-8 text-xs font-mono"
                    />
                    {cred.provider === 'gitlab' && (
                      <Input
                        value={state.oauthResourceUrlDraft}
                        onChange={(e) => dispatch({ type: 'set_oauth_resource_url', value: e.target.value })}
                        placeholder="https://gitlab.com (or self-hosted host)"
                        aria-label="GitLab host URL"
                        className="h-8 text-xs font-mono"
                      />
                    )}
                  </div>
                  <div className="flex items-center justify-end gap-2">
                    <Button
                      size="sm"
                      variant="ghost"
                      type="button"
                      onClick={() => dispatch({ type: 'close_oauth_prompt' })}
                    >
                      Cancel
                    </Button>
                    <Button
                      size="sm"
                      type="submit"
                      disabled={!hasDaemon || busy || !state.oauthClientIdDraft.trim()}
                    >
                      <ExternalLink className="h-3 w-3" />
                      <span>Continue in Browser</span>
                    </Button>
                  </div>
                </form>
              )}

              {/* Manual API Token Fallback Editor */}
              {isEditing && (
                <form
                  className="rounded-lg border border-border/80 bg-background/70 p-3 space-y-2"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!state.secretDraft.trim()) return;
                    saveCredential(cred.provider, state.accountDraft.trim(), state.secretDraft.trim());
                  }}
                >
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <Input
                      value={state.accountDraft}
                      onChange={(e) => dispatch({ type: 'set_account_draft', value: e.target.value })}
                      placeholder={
                        cred.provider === 'jira'
                          ? 'https://company.atlassian.net|email@company.com'
                          : 'Account label / email (optional)'
                      }
                      aria-label={`${cred.label} account`}
                      className="h-8 text-xs"
                    />
                    <Input
                      type="password"
                      autoComplete="off"
                      value={state.secretDraft}
                      onChange={(e) => dispatch({ type: 'set_secret_draft', value: e.target.value })}
                      placeholder={`Paste ${cred.label} token (stored in ${keychainBackend})`}
                      aria-label={`${cred.label} secret token`}
                      className="h-8 text-xs font-mono"
                    />
                  </div>
                  <div className="flex items-center justify-between gap-2 text-[10.5px] text-muted-foreground">
                    <span>Stored directly in {keychainBackend}. Never written to Turso or plaintext JSON.</span>
                    <Button
                      size="sm"
                      type="submit"
                      disabled={!hasDaemon || busy || state.secretDraft.trim().length < 6}
                    >
                      <Lock className="h-3 w-3" />
                      <span>Save to Keychain</span>
                    </Button>
                  </div>
                </form>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );

  return (
    <div className="space-y-6">
      {state.approval && (
        <PluginApprovalDialog
          plugin={state.approval.plugin}
          filesChanged={state.approval.filesChanged}
          locale={locale}
          pending={approving}
          onApprove={() => state.approval && trustPlugin(state.approval.plugin)}
          onClose={() => dispatch({ type: 'close_approval' })}
        />
      )}
      <ConfirmDialog
        open={state.revokingPlugin !== null}
        title={text('revokeTitle', { name: state.revokingPlugin?.name ?? '' })}
        description={text('revokeText')}
        confirmLabel={text('revoke')}
        cancelLabel={text('cancel')}
        destructive
        onConfirm={() => revokePlugin(state.revokingPlugin?.id ?? '')}
        onClose={() => dispatch({ type: 'set_revoking', plugin: null })}
      />
      {state.feedbackBanner && (
        <div
          className={
            state.feedbackBanner.kind === 'error'
              ? 'rounded-lg border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-xs text-rose-200'
              : 'rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-200'
          }
        >
          {state.feedbackBanner.message}
        </div>
      )}

      {showPluginsFirst ? (
        <>
          {renderPluginsSection()}
          {renderCredentialsSection()}
        </>
      ) : (
        <>
          {renderCredentialsSection()}
          {renderPluginsSection()}
        </>
      )}
    </div>
  );
}
