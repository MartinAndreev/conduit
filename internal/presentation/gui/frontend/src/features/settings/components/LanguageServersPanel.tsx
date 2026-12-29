import { useReducer, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Check,
  CheckCircle2,
  Code2,
  Copy,
  HelpCircle,
  Pencil,
  Plus,
  RefreshCw,
  ShieldCheck,
  Terminal,
  Trash2,
  XCircle,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { pushToast } from '@/shared/ui/toast';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { Locale, LSPProfileDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';

export interface LanguageServersPanelProps {
  transport?: DaemonTransport | null;
  mockProfiles?: LSPProfileDTO[];
  locale?: Locale;
}

/** Another way to install a built-in server, next to its `install_hint`. */
const ALTERNATIVE_INSTALL: Record<string, string> = {
  gopls: 'brew install gopls',
  typescript: 'brew install typescript-language-server',
  pyright: 'brew install pyright',
  'rust-analyzer': 'brew install rust-analyzer',
  intelephense: 'pnpm add -g intelephense',
};

interface CustomLSPPreset {
  id: string;
  name: string;
  extensions: string;
  command: string;
  args: string;
  installCmd: string;
}

const CUSTOM_LSP_PRESETS: CustomLSPPreset[] = [
  {
    id: 'clangd',
    name: 'C / C++ (clangd)',
    extensions: '.c, .h, .cpp, .hpp, .cc',
    command: 'clangd',
    args: '',
    installCmd: 'brew install llvm',
  },
  {
    id: 'zls',
    name: 'Zig (zls)',
    extensions: '.zig, .zon',
    command: 'zls',
    args: '',
    installCmd: 'brew install zls',
  },
  {
    id: 'bashls',
    name: 'Bash / Shell',
    extensions: '.sh, .bash, .zsh',
    command: 'bash-language-server',
    args: 'start',
    installCmd: 'npm install -g bash-language-server',
  },
  {
    id: 'yamlls',
    name: 'YAML',
    extensions: '.yaml, .yml',
    command: 'yaml-language-server',
    args: '--stdio',
    installCmd: 'npm install -g yaml-language-server',
  },
];

interface EditorDraftState {
  open: boolean;
  editingId: string | null;
  id: string;
  name: string;
  extensions: string;
  filenames: string;
  command: string;
  args: string;
  installHint: string | null;
  error: string | null;
}

type EditorDraftAction =
  | { type: 'start_add' }
  | { type: 'apply_preset'; preset: CustomLSPPreset }
  | { type: 'start_edit'; profile: LSPProfileDTO }
  | { type: 'close' }
  | { type: 'field'; field: 'id' | 'name' | 'extensions' | 'filenames' | 'command' | 'args'; value: string }
  | { type: 'set_error'; error: string | null };

const INITIAL_DRAFT: EditorDraftState = {
  open: false,
  editingId: null,
  id: '',
  name: '',
  extensions: '',
  filenames: '',
  command: '',
  args: '',
  installHint: null,
  error: null,
};

function draftReducer(state: EditorDraftState, action: EditorDraftAction): EditorDraftState {
  switch (action.type) {
    case 'start_add':
      return { ...INITIAL_DRAFT, open: true };
    case 'apply_preset':
      return {
        open: true,
        editingId: null,
        id: action.preset.id,
        name: action.preset.name,
        extensions: action.preset.extensions,
        filenames: '',
        command: action.preset.command,
        args: action.preset.args,
        installHint: action.preset.installCmd,
        error: null,
      };
    case 'start_edit':
      return {
        open: true,
        editingId: action.profile.id,
        id: action.profile.id,
        name: action.profile.name,
        extensions: (action.profile.extensions ?? []).join(', '),
        filenames: (action.profile.filenames ?? []).join(', '),
        command: action.profile.command,
        args: (action.profile.args ?? []).join(' '),
        installHint: null,
        error: null,
      };
    case 'close':
      return INITIAL_DRAFT;
    case 'field':
      return { ...state, [action.field]: action.value, error: null };
    case 'set_error':
      return { ...state, error: action.error };
    default:
      return state;
  }
}

function CopyCommandPill({ command, label }: { command: string; label?: string }) {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard?.writeText(command);
      setCopied(true);
      pushToast({ title: 'Install command copied', description: command, variant: 'info', durationMs: 2500 });
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      pushToast({ title: 'Copy failed', description: 'Select and copy the command manually.', variant: 'error' });
    }
  };

  return (
    <div className="flex items-center justify-between gap-2 rounded-md border border-border/70 bg-background/80 px-2.5 py-1.5 font-mono text-[10.5px] text-foreground/90">
      <div className="flex min-w-0 items-center gap-1.5">
        <Terminal className="h-3 w-3 shrink-0 text-muted-foreground" />
        {label && <span className="shrink-0 text-muted-foreground">{label}:</span>}
        <code className="truncate select-all">{command}</code>
      </div>
      <button
        type="button"
        onClick={() => void handleCopy()}
        aria-label={`Copy command ${command}`}
        className="inline-flex shrink-0 items-center gap-1 rounded border border-border/60 bg-card/80 px-1.5 py-0.5 text-[10px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground cursor-pointer"
      >
        {copied ? <Check className="h-2.5 w-2.5 text-emerald-400" /> : <Copy className="h-2.5 w-2.5" />}
        <span>{copied ? 'Copied' : 'Copy'}</span>
      </button>
    </div>
  );
}

/** Says which files of a server another one takes first. */
function OverlapNote({ profile, locale }: { profile: LSPProfileDTO; locale: Locale }) {
  return profile.overlaps?.map(({ files, server_name }) => (
    <div key={files} className="text-[10.5px] text-amber-300">
      {t(locale, 'lsp.overlap', { files, server: server_name })}
    </div>
  ));
}

function filesOf(profile: LSPProfileDTO): string {
  return [...(profile.extensions ?? []), ...(profile.filenames ?? [])].join(', ');
}

function PluginServers({ profiles, locale }: { profiles: LSPProfileDTO[]; locale: Locale }) {
  return (
    <section className="space-y-2">
      <h3 className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
        {t(locale, 'lsp.plugins.title', { count: profiles.length })}
      </h3>
      <p className="text-[11px] text-muted-foreground">{t(locale, 'lsp.plugins.order')}</p>
      <ol className="divide-y divide-border/70 rounded-xl border border-border bg-card">
        {profiles.map((p) => (
          <li key={p.id} className="space-y-2 px-4 py-3">
            <div className="flex items-center justify-between gap-3">
              <div className="min-w-0 space-y-1">
                <div className="flex items-center gap-2">
                  <Code2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  <span className="text-xs font-medium text-foreground">{p.name}</span>
                  <Badge variant="outline">{t(locale, 'lsp.plugins.from', { name: p.plugin?.name ?? p.id })}</Badge>
                  <span className="font-mono text-[10.5px] text-muted-foreground">{filesOf(p)}</span>
                </div>
                <div className="truncate font-mono text-[10.5px] text-muted-foreground">
                  {p.executable_path || p.command}
                </div>
                <OverlapNote profile={p} locale={locale} />
              </div>
              <div className="flex shrink-0 items-center gap-2">
                {p.running && <Badge variant="info">{t(locale, 'lsp.running')}</Badge>}
                <Badge variant={p.installed ? 'success' : 'warning'}>
                  {t(locale, p.installed ? 'lsp.installed' : 'lsp.missing')}
                </Badge>
              </div>
            </div>
            {!p.installed && p.install_hint && (
              <CopyCommandPill label={t(locale, 'lsp.install')} command={p.install_hint} />
            )}
          </li>
        ))}
      </ol>
    </section>
  );
}

export function LanguageServersPanel({ transport, mockProfiles, locale = 'en' }: LanguageServersPanelProps) {
  const queryClient = useQueryClient();
  const [draft, dispatch] = useReducer(draftReducer, INITIAL_DRAFT);

  const profilesQuery = useQuery({
    queryKey: daemonKeys.lspProfiles(),
    enabled: Boolean(transport) && !mockProfiles,
    queryFn: async () => {
      if (!transport) return [] as LSPProfileDTO[];
      const res = await transport.request<{ profiles: LSPProfileDTO[] }>('GET', '/api/v1/lsp/profiles');
      return res.profiles ?? [];
    },
  });

  const profiles = mockProfiles ?? profilesQuery.data ?? [];
  const userProfiles = profiles.filter((p) => p.source === 'user');
  const pluginProfiles = profiles.filter((p) => p.source === 'plugin');
  const builtinProfiles = profiles.filter((p) => p.source !== 'user' && p.source !== 'plugin');

  const saveMutation = useMutation({
    mutationFn: async (nextUserProfiles: LSPProfileDTO[]) => {
      if (!transport) throw new Error('Daemon transport unavailable');
      const res = await transport.request<{ profiles: LSPProfileDTO[] }>(
        'PUT',
        '/api/v1/lsp/profiles',
        { profiles: nextUserProfiles },
      );
      return res.profiles ?? [];
    },
    onSuccess: (updated) => {
      queryClient.setQueryData(daemonKeys.lspProfiles(), updated);
      dispatch({ type: 'close' });
      pushToast({ title: 'Language servers saved', variant: 'success' });
    },
  });

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const id = draft.id.trim().toLowerCase().replace(/[^a-z0-9._-]/g, '-');
    const command = draft.command.trim();
    const extensions = draft.extensions
      .split(/[,\s]+/)
      .map((ext) => ext.trim())
      .filter(Boolean)
      .map((ext) => (ext.startsWith('.') ? ext : `.${ext}`));

    if (!id) {
      dispatch({ type: 'set_error', error: 'Server ID is required (e.g. zls).' });
      return;
    }
    if (!command) {
      dispatch({ type: 'set_error', error: 'Executable command is required (e.g. zls).' });
      return;
    }
    const filenames = draft.filenames
      .split(',')
      .map((name) => name.trim())
      .filter(Boolean);
    if (extensions.length + filenames.length === 0) {
      dispatch({ type: 'set_error', error: t(locale, 'lsp.filesRequired') });
      return;
    }

    const args = draft.args
      .split(/\s+/)
      .map((a) => a.trim())
      .filter(Boolean);
    const nextEntry: LSPProfileDTO = {
      id,
      name: draft.name.trim() || id,
      language_ids: [id],
      extensions,
      filenames,
      command,
      args,
      source: 'user',
      installed: false,
    };

    const withoutCurrent = userProfiles.filter((p) => p.id !== (draft.editingId ?? id));
    saveMutation.mutate([...withoutCurrent, nextEntry]);
  };

  const handleDelete = (id: string) => {
    const remaining = userProfiles.filter((p) => p.id !== id);
    saveMutation.mutate(remaining);
  };

  return (
    <div className="space-y-5">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 className="text-xs font-medium text-muted-foreground">Language Servers (LSP)</h2>
          <p className="mt-0.5 text-[11px] text-muted-foreground/80">
            Powers editor completions, diagnostics, hover docs, and go-to-definition across worktrees.
          </p>
        </div>
        <div className="flex items-center gap-1.5">
          {transport && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => void profilesQuery.refetch()}
              disabled={profilesQuery.isFetching}
            >
              <RefreshCw className="h-3.5 w-3.5" />
              <span>Rescan</span>
            </Button>
          )}
          <Button
            size="sm"
            onClick={() => dispatch({ type: 'start_add' })}
            disabled={!transport}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>Add Custom Server</span>
          </Button>
        </div>
      </div>

      {/* Setup & Security Guide */}
      <div className="space-y-2 rounded-xl border border-border/80 bg-card/60 px-3.5 py-3 text-[11px] text-muted-foreground">
        <div className="flex items-center gap-1.5 font-medium text-foreground">
          <HelpCircle className="h-3.5 w-3.5 text-sky-400" />
          <span>How to install &amp; connect a Language Server</span>
        </div>
        <ol className="list-decimal space-y-1 pl-4 leading-relaxed">
          <li>
            Install the LSP binary in your terminal (see the copyable command under any{' '}
            <span className="text-foreground/90">Missing</span> server below). Conduit automatically scans{' '}
            <code className="font-mono text-foreground/85">PATH</code>,{' '}
            <code className="font-mono text-foreground/85">~/go/bin</code>,{' '}
            <code className="font-mono text-foreground/85">~/.local/bin</code>, and{' '}
            <code className="font-mono text-foreground/85">~/.cargo/bin</code>.
          </li>
          <li>
            Click <span className="font-medium text-foreground/90">Rescan</span> above — built-in servers turn green
            immediately once found.
          </li>
          <li>
            For other languages (C/C++, Zig, PHP, YAML, Bash, etc.), click{' '}
            <span className="font-medium text-foreground/90">Add Custom Server</span> or pick a quick preset to register
            it in <code className="font-mono text-foreground/85">~/.conduit/lsp-profiles.json</code>.
          </li>
        </ol>
        <div className="flex items-start gap-2 rounded-lg border border-emerald-500/20 bg-emerald-500/8 px-2.5 py-1.5 text-[10.5px] text-emerald-200/90">
          <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
          <span>
            <strong className="text-emerald-100">Security note:</strong> Repository{' '}
            <code className="font-mono">.conduit/lsp-profiles.json</code> files are ignored so untrusted repos can never
            execute arbitrary binaries.
          </span>
        </div>
      </div>

      {draft.open && (
        <form
          onSubmit={handleSubmit}
          className="space-y-3 rounded-xl border border-primary/35 bg-card p-4"
        >
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-semibold text-foreground">
              {draft.editingId ? `Edit Custom LSP (${draft.editingId})` : 'Add Custom Language Server'}
            </h3>
            <Button size="sm" variant="ghost" type="button" onClick={() => dispatch({ type: 'close' })}>
              Cancel
            </Button>
          </div>

          {!draft.editingId && (
            <div className="space-y-1.5">
              <div className="text-[10.5px] text-muted-foreground">Quick templates (prefills command &amp; extensions):</div>
              <div className="flex flex-wrap gap-1.5">
                {CUSTOM_LSP_PRESETS.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    onClick={() => dispatch({ type: 'apply_preset', preset })}
                    className="rounded-md border border-border/80 bg-background/70 px-2 py-1 text-[10.5px] text-foreground/85 transition-colors hover:border-primary/50 hover:bg-accent cursor-pointer"
                  >
                    {preset.name}
                  </button>
                ))}
              </div>
            </div>
          )}

          {draft.installHint && (
            <CopyCommandPill label="Install first" command={draft.installHint} />
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="space-y-1 text-[11px]">
              <span className="text-muted-foreground">Profile ID</span>
              <Input
                value={draft.id}
                disabled={Boolean(draft.editingId)}
                onChange={(e) => dispatch({ type: 'field', field: 'id', value: e.target.value })}
                placeholder="zls"
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-[11px]">
              <span className="text-muted-foreground">Display Name</span>
              <Input
                value={draft.name}
                onChange={(e) => dispatch({ type: 'field', field: 'name', value: e.target.value })}
                placeholder="Zig Language Server"
                className="h-8 text-xs"
              />
            </label>
            <label className="space-y-1 text-[11px]">
              <span className="text-muted-foreground">Executable Command</span>
              <Input
                value={draft.command}
                onChange={(e) => dispatch({ type: 'field', field: 'command', value: e.target.value })}
                placeholder="zls"
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-[11px]">
              <span className="text-muted-foreground">Arguments (space-separated, optional)</span>
              <Input
                value={draft.args}
                onChange={(e) => dispatch({ type: 'field', field: 'args', value: e.target.value })}
                placeholder="--stdio"
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-[11px]">
              <span className="text-muted-foreground">{t(locale, 'lsp.fileNames')}</span>
              <Input
                value={draft.filenames}
                onChange={(e) => dispatch({ type: 'field', field: 'filenames', value: e.target.value })}
                placeholder="Justfile"
                className="h-8 font-mono text-xs"
              />
            </label>
            <label className="space-y-1 text-[11px]">
              <span className="text-muted-foreground">File Extensions (comma-separated)</span>
              <Input
                value={draft.extensions}
                onChange={(e) => dispatch({ type: 'field', field: 'extensions', value: e.target.value })}
                placeholder=".zig, .zon"
                className="h-8 font-mono text-xs"
              />
            </label>
          </div>
          {draft.error && <div className="text-[11px] text-rose-300">{draft.error}</div>}
          <div className="flex justify-end gap-2">
            <Button size="sm" type="submit" disabled={saveMutation.isPending}>
              {saveMutation.isPending ? 'Saving…' : 'Save Language Server'}
            </Button>
          </div>
        </form>
      )}

      {/* Custom User Servers */}
      <section className="space-y-2">
        <h3 className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
          Custom User Servers ({userProfiles.length})
        </h3>
        {userProfiles.length === 0 ? (
          <div className="rounded-xl border border-dashed border-border/80 bg-card/40 px-4 py-5 text-center text-xs text-muted-foreground">
            No custom language servers configured yet. Click &ldquo;Add Custom Server&rdquo; above to add a template or
            register your own binary.
          </div>
        ) : (
          <div className="divide-y divide-border/70 rounded-xl border border-border bg-card">
            {userProfiles.map((p) => (
              <div key={p.id} className="flex items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2">
                    <Code2 className="h-3.5 w-3.5 shrink-0 text-violet-400" />
                    <span className="text-xs font-medium text-foreground">{p.name}</span>
                    <Badge variant="outline" className="font-mono text-[10px]">
                      {p.id}
                    </Badge>
                    {p.installed ? (
                      <Badge variant="success" className="text-[10px]">
                        <CheckCircle2 className="mr-1 h-2.5 w-2.5" />
                        Installed
                      </Badge>
                    ) : (
                      <Badge variant="warning" className="text-[10px]">
                        <XCircle className="mr-1 h-2.5 w-2.5" />
                        Not found in PATH
                      </Badge>
                    )}
                  </div>
                  <div className="truncate font-mono text-[10.5px] text-muted-foreground">
                    {p.command} {(p.args ?? []).join(' ')} · {filesOf(p)}
                  </div>
                  <OverlapNote profile={p} locale={locale} />
                  {p.executable_path && (
                    <div className="truncate font-mono text-[10px] text-muted-foreground/70">
                      {p.executable_path}
                    </div>
                  )}
                </div>
                <div className="flex items-center gap-1 shrink-0">
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Edit ${p.name}`}
                    onClick={() => dispatch({ type: 'start_edit', profile: p })}
                  >
                    <Pencil className="h-3.5 w-3.5" />
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Delete ${p.name}`}
                    onClick={() => handleDelete(p.id)}
                    disabled={saveMutation.isPending}
                  >
                    <Trash2 className="h-3.5 w-3.5 text-rose-400" />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Built-in Servers */}
      <section className="space-y-2">
        <h3 className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
          Built-in Language Servers ({builtinProfiles.length})
        </h3>
        <div className="divide-y divide-border/70 rounded-xl border border-border bg-card">
          {builtinProfiles.map((p) => {
            const alternative = ALTERNATIVE_INSTALL[p.id];
            return (
              <div key={p.id} className="space-y-2 px-4 py-3">
                <div className="flex items-center justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="flex items-center gap-2">
                      <Code2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                      <span className="text-xs font-medium text-foreground">{p.name}</span>
                      <span className="font-mono text-[10.5px] text-muted-foreground">{filesOf(p)}</span>
                    </div>
                    <div className="truncate font-mono text-[10.5px] text-muted-foreground">
                      {p.executable_path || p.command}
                    </div>
                    <OverlapNote profile={p} locale={locale} />
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    {p.running && (
                      <Badge variant="outline" className="border-sky-500/40 text-sky-300 text-[10px]">
                        Running
                      </Badge>
                    )}
                    {p.installed ? (
                      <Badge variant="success" className="text-[10px]">
                        <CheckCircle2 className="mr-1 h-2.5 w-2.5" />
                        Installed
                      </Badge>
                    ) : (
                      <Badge variant="secondary" className="text-[10px]">
                        Missing ({p.command})
                      </Badge>
                    )}
                  </div>
                </div>

                {!p.installed && p.install_hint && (
                  <div className="space-y-1 pl-5">
                    <CopyCommandPill label="Install" command={p.install_hint} />
                    {alternative && (
                      <div className="text-[10px] text-muted-foreground/80">
                        Alternative: <code className="font-mono text-foreground/80">{alternative}</code> · then click{' '}
                        <span className="text-foreground/90">Rescan</span>
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </section>

      {pluginProfiles.length > 0 && <PluginServers profiles={pluginProfiles} locale={locale} />}
    </div>
  );
}
