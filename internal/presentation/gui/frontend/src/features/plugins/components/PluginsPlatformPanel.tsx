import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Cpu,
  KeyRound,
  Layers,
  Lock,
  Plug,
  Puzzle,
  RefreshCw,
  RotateCw,
  ShieldCheck,
  Terminal,
  Trash2,
} from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  CredentialDescriptorDTO,
  PluginLifecycleState,
  PluginRuntimeSnapshotDTO,
} from '@/shared/api/types';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { HintTooltip } from '@/shared/ui/tooltip';
import { usePluginsPlatform } from '../hooks/usePluginsPlatform';

export interface PluginsPlatformPanelProps {
  transport: DaemonTransport | null;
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
  starting: { label: 'Starting', variant: 'warning' },
  degraded: { label: 'Degraded', variant: 'warning' },
  crashed: { label: 'Crashed', variant: 'destructive' },
  stopped: { label: 'Stopped', variant: 'secondary' },
  disabled: { label: 'Disabled', variant: 'secondary' },
  discovered: { label: 'Discovered', variant: 'outline' },
};

export function PluginsPlatformPanel({
  transport,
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
    trustPlugin,
    restartPlugin,
    healthCheckPlugin,
    saveCredential,
    deleteCredential,
  } = usePluginsPlatform({
    transport,
    workspaceRoot,
    initialPlugins,
    initialCredentials,
    initialBackend,
  });

  const showPluginsFirst = mode === 'plugins';

  const renderPluginsSection = () => (
    <section className="space-y-2.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Puzzle className="h-3.5 w-3.5 text-sky-400" />
          <h2 className="text-xs font-medium text-muted-foreground">
            3-Layer Plugin Platform (`plugin.json`) · {plugins.length} discovered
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

      {warnings.length > 0 && (
        <div className="rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200 space-y-1">
          <div className="flex items-center gap-1.5 font-medium">
            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
            <span>Manifest validation warnings ({warnings.length})</span>
          </div>
          {warnings.map((w, i) => (
            <div key={i} className="font-mono text-[10.5px] opacity-90 truncate">
              {w}
            </div>
          ))}
        </div>
      )}

      <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
        {plugins.map((plugin) => {
          const badgeMeta = STATE_BADGE[plugin.state] ?? STATE_BADGE.discovered;
          const expanded = state.selectedPluginId === plugin.id;
          const caps = plugin.manifest.backend?.capabilities ?? [];
          const slots = plugin.manifest.ui?.slots ?? [];
          const lsps = plugin.manifest.editor?.lsp_profiles ?? [];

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
                      <Badge variant={badgeMeta.variant} className="text-[10px]">
                        {badgeMeta.label}
                      </Badge>
                      {plugin.layers.backend && (
                        <Badge variant="outline" className="text-[10px] gap-1">
                          <Cpu className="h-2.5 w-2.5 text-sky-400" /> Backend
                        </Badge>
                      )}
                      {plugin.layers.ui && (
                        <Badge variant="outline" className="text-[10px] gap-1">
                          <Layers className="h-2.5 w-2.5 text-violet-400" /> UI
                        </Badge>
                      )}
                      {plugin.layers.editor && (
                        <Badge variant="outline" className="text-[10px] gap-1">
                          <Terminal className="h-2.5 w-2.5 text-emerald-400" /> Editor
                        </Badge>
                      )}
                    </div>
                    {plugin.description && (
                      <div className="mt-0.5 text-[11px] text-muted-foreground">{plugin.description}</div>
                    )}
                    <div className="mt-1 flex flex-wrap items-center gap-2 font-mono text-[10px] text-muted-foreground/85">
                      <span>{plugin.id}</span>
                      <span>·</span>
                      <span>{plugin.source === 'builtin' ? 'Official built-in' : plugin.source}</span>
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
                      {caps.length > 0 && (
                        <>
                          <span>·</span>
                          <span>contracts: {caps.join(', ')}</span>
                        </>
                      )}
                    </div>
                  </div>
                </button>

                <div className="flex shrink-0 items-center gap-1.5">
                  {!plugin.trusted && (
                    <HintTooltip label="Explicitly approve this workspace plugin before enabling it">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => trustPlugin(plugin.id)}
                        disabled={!hasDaemon || busy}
                        className="border-amber-500/45 text-amber-200 hover:bg-amber-500/15"
                      >
                        <ShieldCheck className="h-3.5 w-3.5" />
                        <span>Trust</span>
                      </Button>
                    </HintTooltip>
                  )}
                  {plugin.enabled &&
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
                    disabled={!hasDaemon || busy || !plugin.trusted}
                    onCheckedChange={(checked) => togglePlugin(plugin.id, checked)}
                    aria-label={`Enable ${plugin.name}`}
                  />
                </div>
              </div>

              {plugin.last_error && (
                <div className="rounded-md border border-rose-500/35 bg-rose-500/10 px-2.5 py-1.5 font-mono text-[10.5px] text-rose-200">
                  {plugin.last_error}
                </div>
              )}

              {expanded && (
                <div className="ml-5 rounded-lg border border-border/80 bg-background/60 p-3 text-[11px] space-y-2">
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <div className="text-[10px] uppercase tracking-wider text-muted-foreground">Transport</div>
                      <div className="font-mono text-foreground/90">
                        {plugin.manifest.backend?.transport ?? 'declarative-only'}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] uppercase tracking-wider text-muted-foreground">Credential Store</div>
                      <div className="font-mono text-foreground/90">
                        {plugin.manifest.backend?.credential_provider
                          ? `keychain:${plugin.manifest.backend.credential_provider}`
                          : 'none required'}
                      </div>
                    </div>
                  </div>
                  {slots.length > 0 && (
                    <div>
                      <div className="text-[10px] uppercase tracking-wider text-muted-foreground">UI Slots</div>
                      <div className="mt-1 flex flex-wrap gap-1">
                        {slots.map((slot) => (
                          <Badge key={slot} variant="secondary" className="font-mono text-[10px]">
                            {slot}
                          </Badge>
                        ))}
                      </div>
                    </div>
                  )}
                  {lsps.length > 0 && (
                    <div>
                      <div className="text-[10px] uppercase tracking-wider text-muted-foreground">Editor LSP Profiles</div>
                      <div className="mt-1 flex flex-wrap gap-1">
                        {lsps.map((prof) => (
                          <Badge key={prof.language_id} variant="secondary" className="font-mono text-[10px]">
                            {prof.language_id}: {prof.command}
                          </Badge>
                        ))}
                      </div>
                    </div>
                  )}
                  {plugin.stderr_tail && plugin.stderr_tail.length > 0 && (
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
            OS Keychain Credential Store & CLI Sessions
          </h2>
        </div>
        <Badge variant="success" className="gap-1 text-[10px]">
          <Lock className="h-2.5 w-2.5" />
          {keychainBackend}
        </Badge>
      </div>

      <div className="rounded-xl border border-border bg-card divide-y divide-border/70">
        {credentials.map((cred) => {
          const isEditing = state.editingProvider === cred.provider;
          return (
            <div key={cred.provider} className="px-4 py-3 space-y-2.5">
              <div className="flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-xs font-semibold text-foreground">{cred.label}</span>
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
                    <div className="mt-0.5 font-mono text-[10px] text-muted-foreground/80">
                      Account: {cred.account}
                    </div>
                  )}
                  {cred.error && (
                    <div className="mt-1 rounded border border-amber-500/35 bg-amber-500/10 px-2 py-1 font-mono text-[10px] text-amber-200">
                      {cred.error}
                    </div>
                  )}
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={!hasDaemon || busy}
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
                    {isEditing ? 'Cancel' : cred.source === 'os_keychain' ? 'Update token' : 'Add token'}
                  </Button>
                  {cred.source === 'os_keychain' && (
                    <HintTooltip label="Delete token from OS Keychain">
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={!hasDaemon || busy}
                        onClick={() => deleteCredential(cred.provider)}
                        aria-label={`Remove ${cred.label} token`}
                      >
                        <Trash2 className="h-3.5 w-3.5 text-rose-400" />
                      </Button>
                    </HintTooltip>
                  )}
                </div>
              </div>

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
                      placeholder="Account label / email (optional)"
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
