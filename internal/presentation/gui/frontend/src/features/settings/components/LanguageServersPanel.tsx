import { useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Code2, Pencil, Plus, RefreshCw, ShieldCheck, Trash2, XCircle } from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { pushToast } from '@/shared/ui/toast';
import type { DaemonTransport } from '@/shared/api/http';
import type { LSPProfileDTO } from '@/shared/api/types';

export interface LanguageServersPanelProps {
  transport?: DaemonTransport | null;
  mockProfiles?: LSPProfileDTO[];
}

interface EditorDraftState {
  open: boolean;
  editingId: string | null;
  id: string;
  name: string;
  extensions: string;
  command: string;
  args: string;
  error: string | null;
}

type EditorDraftAction =
  | { type: 'start_add' }
  | { type: 'start_edit'; profile: LSPProfileDTO }
  | { type: 'close' }
  | { type: 'field'; field: 'id' | 'name' | 'extensions' | 'command' | 'args'; value: string }
  | { type: 'set_error'; error: string | null };

const INITIAL_DRAFT: EditorDraftState = {
  open: false,
  editingId: null,
  id: '',
  name: '',
  extensions: '',
  command: '',
  args: '',
  error: null,
};

function draftReducer(state: EditorDraftState, action: EditorDraftAction): EditorDraftState {
  switch (action.type) {
    case 'start_add':
      return { ...INITIAL_DRAFT, open: true };
    case 'start_edit':
      return {
        open: true,
        editingId: action.profile.id,
        id: action.profile.id,
        name: action.profile.name,
        extensions: (action.profile.extensions ?? []).join(', '),
        command: action.profile.command,
        args: (action.profile.args ?? []).join(' '),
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

export function LanguageServersPanel({ transport, mockProfiles }: LanguageServersPanelProps) {
  const queryClient = useQueryClient();
  const [draft, dispatch] = useReducer(draftReducer, INITIAL_DRAFT);

  const profilesQuery = useQuery({
    queryKey: ['lsp', 'profiles'],
    enabled: Boolean(transport) && !mockProfiles,
    queryFn: async () => {
      if (!transport) return [] as LSPProfileDTO[];
      const res = await transport.request<{ profiles: LSPProfileDTO[] }>('GET', '/api/v1/lsp/profiles');
      return res.profiles ?? [];
    },
  });

  const profiles = mockProfiles ?? profilesQuery.data ?? [];
  const userProfiles = profiles.filter((p) => p.source === 'user');
  const builtinProfiles = profiles.filter((p) => p.source !== 'user');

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
      queryClient.setQueryData(['lsp', 'profiles'], updated);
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
    if (extensions.length === 0) {
      dispatch({ type: 'set_error', error: 'At least one file extension is required (e.g. .zig).' });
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

      <div className="flex items-start gap-2.5 rounded-xl border border-emerald-500/25 bg-emerald-500/8 px-3.5 py-2.5 text-[11px] text-emerald-200/90">
        <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />
        <div>
          <span className="font-medium text-emerald-100">User-owned configuration only:</span>{' '}
          Repository <code className="font-mono">.conduit/lsp-profiles.json</code> files are ignored so untrusted
          repositories can never execute arbitrary commands. Custom servers added here are saved to{' '}
          <code className="font-mono">~/.conduit/lsp-profiles.json</code>.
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
            <label className="space-y-1 text-[11px] sm:col-span-2">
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
            No custom language servers configured yet. Click &ldquo;Add Custom Server&rdquo; to register additional LSP binaries or override a built-in server.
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
                        Not found
                      </Badge>
                    )}
                  </div>
                  <div className="truncate font-mono text-[10.5px] text-muted-foreground">
                    {p.command} {(p.args ?? []).join(' ')} · {(p.extensions ?? []).join(', ')}
                  </div>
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
          {builtinProfiles.map((p) => (
            <div key={p.id} className="flex items-center justify-between gap-3 px-4 py-3">
              <div className="min-w-0 space-y-1">
                <div className="flex items-center gap-2">
                  <Code2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                  <span className="text-xs font-medium text-foreground">{p.name}</span>
                  <span className="font-mono text-[10.5px] text-muted-foreground">
                    {(p.extensions ?? []).join(', ')}
                  </span>
                </div>
                <div className="truncate font-mono text-[10.5px] text-muted-foreground">
                  {p.executable_path || p.command}
                </div>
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
          ))}
        </div>
      </section>
    </div>
  );
}
