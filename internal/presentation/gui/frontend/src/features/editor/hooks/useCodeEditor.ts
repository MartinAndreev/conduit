import { useCallback, useEffect, useId, useMemo, useReducer, useRef, useSyncExternalStore } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  FileContentDTO,
  LSPDiagnosticDTO,
  LSPHoverResultDTO,
  LSPLocationDTO,
  LSPSignatureHelpDTO,
  LSPSyncResultDTO,
  SearchMatchDTO,
} from '@/shared/api/types';
import { setUnsavedFiles } from '@/shared/lib/unsavedFiles';
import { createEditorQueries } from '../api/queries';
import { createEditorCommands } from '../api/commands';
import { getPluginServers, onPluginServersChange } from '../plugins/registry';

export interface TabBufferEntry {
  draft: string;
  savedContent: string;
  dirty: boolean;
  diagnostics: LSPDiagnosticDTO[];
}

export interface MissingServer {
  id: string;
  name: string;
  installHint: string;
}

export interface CodeEditorState {
  filePath: string;
  draft: string;
  savedContent: string;
  dirty: boolean;
  wordWrap: boolean;
  diagnostics: LSPDiagnosticDTO[];
  buffersByPath: Record<string, TabBufferEntry>;
  diagnosticsOpen: boolean;
  lspAvailable: boolean;
  lspServerName: string;
  lspReason: string;
  missingServer: MissingServer | null;
  searchOpen: boolean;
  searchQuery: string;
  searchMatches: SearchMatchDTO[];
  searchTruncated: boolean;
  searching: boolean;
  jumpTarget: { path?: string; line: number; col: number; nonce: number } | null;
  statusMessage: string | null;
}

export type CodeEditorAction =
  | { type: 'load_file'; path: string; content: string }
  | { type: 'evict_buffer'; path: string }
  | { type: 'set_draft'; content: string }
  | { type: 'mark_saved'; content: string }
  | { type: 'toggle_word_wrap' }
  | {
      type: 'set_lsp_sync';
      available: boolean;
      serverName: string;
      reason: string;
      missingServer: MissingServer | null;
      diagnostics: LSPDiagnosticDTO[];
    }
  | { type: 'toggle_diagnostics' }
  | { type: 'toggle_search'; open?: boolean }
  | { type: 'set_search_query'; query: string }
  | { type: 'set_search_loading'; loading: boolean }
  | { type: 'set_search_results'; matches: SearchMatchDTO[]; truncated: boolean }
  | { type: 'jump_to'; path?: string; line: number; col?: number }
  | { type: 'set_status'; message: string | null };

export const initialCodeEditorState: CodeEditorState = {
  filePath: '',
  draft: '',
  savedContent: '',
  dirty: false,
  wordWrap: true,
  diagnostics: [],
  buffersByPath: {},
  diagnosticsOpen: false,
  lspAvailable: false,
  lspServerName: '',
  lspReason: '',
  missingServer: null,
  searchOpen: false,
  searchQuery: '',
  searchMatches: [],
  searchTruncated: false,
  searching: false,
  jumpTarget: null,
  statusMessage: null,
};

export function codeEditorReducer(state: CodeEditorState, action: CodeEditorAction): CodeEditorState {
  switch (action.type) {
    case 'load_file': {
      const existing = state.buffersByPath[action.path];
      const keepUnsavedDraft = Boolean(existing && existing.dirty);
      const nextDraft = keepUnsavedDraft ? existing.draft : action.content;
      const nextSaved = action.content;
      const nextDirty = nextDraft !== nextSaved;
      const nextDiags = existing?.diagnostics ?? [];
      return {
        ...state,
        filePath: action.path,
        draft: nextDraft,
        savedContent: nextSaved,
        dirty: nextDirty,
        diagnostics: nextDiags,
        buffersByPath: {
          ...state.buffersByPath,
          [action.path]: {
            draft: nextDraft,
            savedContent: nextSaved,
            dirty: nextDirty,
            diagnostics: nextDiags,
          },
        },
        lspAvailable: false,
        lspServerName: '',
        lspReason: '',
        missingServer: null,
        statusMessage: null,
      };
    }
    case 'evict_buffer': {
      const nextBuffers = { ...state.buffersByPath };
      delete nextBuffers[action.path];
      if (state.filePath === action.path) {
        return {
          ...state,
          filePath: '',
          draft: '',
          savedContent: '',
          dirty: false,
          diagnostics: [],
          lspAvailable: false,
          lspServerName: '',
          lspReason: '',
          missingServer: null,
          statusMessage: null,
          buffersByPath: nextBuffers,
        };
      }
      if (!(action.path in state.buffersByPath)) return state;
      return { ...state, buffersByPath: nextBuffers };
    }
    case 'set_draft': {
      const nextDirty = action.content !== state.savedContent;
      const nextBuffers = state.filePath
        ? {
            ...state.buffersByPath,
            [state.filePath]: {
              draft: action.content,
              savedContent: state.savedContent,
              dirty: nextDirty,
              diagnostics: state.diagnostics,
            },
          }
        : state.buffersByPath;
      return {
        ...state,
        draft: action.content,
        dirty: nextDirty,
        buffersByPath: nextBuffers,
        statusMessage: null,
      };
    }
    case 'mark_saved': {
      const nextDirty = state.draft !== action.content;
      const nextBuffers = state.filePath
        ? {
            ...state.buffersByPath,
            [state.filePath]: {
              draft: state.draft,
              savedContent: action.content,
              dirty: nextDirty,
              diagnostics: state.diagnostics,
            },
          }
        : state.buffersByPath;
      return {
        ...state,
        savedContent: action.content,
        dirty: nextDirty,
        buffersByPath: nextBuffers,
        statusMessage: 'Saved',
      };
    }
    case 'toggle_word_wrap':
      return { ...state, wordWrap: !state.wordWrap };
    case 'set_lsp_sync': {
      const nextBuffers = state.filePath
        ? {
            ...state.buffersByPath,
            [state.filePath]: {
              draft: state.draft,
              savedContent: state.savedContent,
              dirty: state.dirty,
              diagnostics: action.diagnostics,
            },
          }
        : state.buffersByPath;
      return {
        ...state,
        lspAvailable: action.available,
        lspServerName: action.serverName,
        lspReason: action.reason,
        missingServer: action.missingServer,
        diagnostics: action.diagnostics,
        buffersByPath: nextBuffers,
      };
    }
    case 'toggle_diagnostics':
      return { ...state, diagnosticsOpen: !state.diagnosticsOpen };
    case 'toggle_search':
      return { ...state, searchOpen: action.open !== undefined ? action.open : !state.searchOpen };
    case 'set_search_query':
      return { ...state, searchQuery: action.query };
    case 'set_search_loading':
      return { ...state, searching: action.loading };
    case 'set_search_results':
      return {
        ...state,
        searching: false,
        searchMatches: action.matches,
        searchTruncated: action.truncated,
      };
    case 'jump_to':
      return {
        ...state,
        jumpTarget: {
          path: action.path,
          line: Math.max(1, action.line),
          col: Math.max(1, action.col ?? 1),
          nonce: Date.now() + Math.random(),
        },
      };
    case 'set_status':
      return { ...state, statusMessage: action.message };
    default:
      return state;
  }
}

function lspSyncAction(res: LSPSyncResultDTO): CodeEditorAction {
  const serverName = res.server_name || res.profile_id || '';
  return {
    type: 'set_lsp_sync',
    available: res.available,
    serverName,
    reason: res.reason || '',
    missingServer:
      res.status === 'not_installed'
        ? { id: res.profile_id || serverName, name: serverName, installHint: res.install_hint || '' }
        : null,
    diagnostics: res.diagnostics ?? [],
  };
}

export interface UseCodeEditorOptions {
  transport?: DaemonTransport | null;
  projectId?: string;
  worktreeId?: string;
  file: FileContentDTO | null;
  onSelectFile?: (path: string) => void;
}

export function useCodeEditor({
  transport,
  projectId,
  worktreeId,
  file,
  onSelectFile,
}: UseCodeEditorOptions) {
  const [state, dispatch] = useReducer(codeEditorReducer, initialCodeEditorState);
  const queryClient = useQueryClient();

  const api = useMemo(
    () =>
      transport
        ? { queries: createEditorQueries(transport), commands: createEditorCommands(transport) }
        : null,
    [transport],
  );

  // Sync local buffer whenever a different file loads from daemon.
  useEffect(() => {
    if (!file || file.preview !== 'text') return;
    if (file.path !== state.filePath || (!state.dirty && file.content !== state.savedContent)) {
      dispatch({ type: 'load_file', path: file.path, content: file.content ?? '' });
    }
  }, [file?.path, file?.content, file?.preview, state.dirty, state.filePath, state.savedContent]);

  // Debounced LSP document sync for live compiler diagnostics. A plugin that comes or goes can change the server.
  const pluginServers = useSyncExternalStore(onPluginServersChange, getPluginServers);
  const syncTimerRef = useRef<number | null>(null);
  useEffect(() => {
    if (!api || !projectId || !state.filePath || file?.preview !== 'text') return;
    if (syncTimerRef.current) window.clearTimeout(syncTimerRef.current);

    syncTimerRef.current = window.setTimeout(() => {
      void api.commands
        .syncLspDocument(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content: state.draft,
          saved: false,
        })
        .then((res) => {
          dispatch(lspSyncAction(res));
        })
        .catch(() => {
          // Ignore transient sync failures when LSP is unavailable.
        });
    }, 320);

    return () => {
      if (syncTimerRef.current) window.clearTimeout(syncTimerRef.current);
    };
  }, [api, file?.preview, pluginServers, projectId, state.draft, state.filePath, worktreeId]);

  const saveMutation = useMutation({
    mutationFn: async (contentToSave: string) => {
      if (!api || !projectId || !state.filePath) throw new Error('Daemon unavailable');
      const saved = await api.commands.saveFile(projectId, {
        worktree_id: worktreeId,
        path: state.filePath,
        content: contentToSave,
      });
      // Immediately notify LSP of save for fresh diagnostics.
      void api.commands
        .syncLspDocument(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content: contentToSave,
          saved: true,
        })
        .then((res) => {
          dispatch(lspSyncAction(res));
        })
        .catch(() => {});
      return saved;
    },
    onSuccess: (saved) => {
      dispatch({ type: 'mark_saved', content: saved.content ?? state.draft });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
    },
    onError: (err) => {
      dispatch({
        type: 'set_status',
        message: err instanceof Error ? `Save failed: ${err.message}` : 'Save failed',
      });
    },
  });

  const handleSave = useCallback(() => {
    if (!state.filePath || saveMutation.isPending) return;
    if (!api || !projectId) {
      dispatch({ type: 'mark_saved', content: state.draft });
      return;
    }
    saveMutation.mutate(state.draft);
  }, [api, projectId, saveMutation, state.draft, state.filePath]);

  const saveBuffersByPaths = useCallback(
    async (paths: string[]): Promise<boolean> => {
      const targets = paths.filter((p) => {
        const entry = state.buffersByPath[p];
        return entry ? entry.dirty : p === state.filePath && state.dirty;
      });
      if (targets.length === 0) return true;
      if (!api || !projectId) {
        if (targets.includes(state.filePath)) {
          dispatch({ type: 'mark_saved', content: state.draft });
        }
        return true;
      }
      try {
        for (const p of targets) {
          const content =
            p === state.filePath
              ? state.draft
              : (state.buffersByPath[p]?.draft ?? '');
          await api.commands.saveFile(projectId, {
            worktree_id: worktreeId,
            path: p,
            content,
          });
          if (p === state.filePath) {
            dispatch({ type: 'mark_saved', content });
          }
        }
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
        return true;
      } catch (err) {
        dispatch({
          type: 'set_status',
          message: err instanceof Error ? `Save failed: ${err.message}` : 'Save failed',
        });
        return false;
      }
    },
    [api, projectId, queryClient, state.buffersByPath, state.dirty, state.draft, state.filePath, worktreeId],
  );

  const handleComplete = useCallback(
    async (line: number, character: number, content: string) => {
      if (!api || !projectId || !state.filePath) return [];
      try {
        const res = await api.queries.lspComplete(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content,
          line,
          character,
        });
        return res.items ?? [];
      } catch {
        return [];
      }
    },
    [api, projectId, state.filePath, worktreeId],
  );

  const handleOpenLocation = useCallback(
    (loc: LSPLocationDTO) => {
      const targetLine = (loc.range?.start?.line ?? 0) + 1;
      const targetCol = (loc.range?.start?.character ?? 0) + 1;
      if (loc.external || !loc.path) {
        dispatch({
          type: 'set_status',
          message: `External definition: ${loc.path || loc.uri}:${targetLine}`,
        });
        return;
      }
      if (loc.path !== state.filePath && onSelectFile) {
        onSelectFile(loc.path);
      }
      dispatch({ type: 'jump_to', path: loc.path, line: targetLine, col: targetCol });
    },
    [onSelectFile, state.filePath],
  );

  const handleDefinition = useCallback(
    async (line: number, character: number, content: string) => {
      if (!api || !projectId || !state.filePath) return;
      try {
        const res = await api.queries.lspDefinition(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content,
          line,
          character,
        });
        const first = res.locations?.[0];
        if (!first) {
          dispatch({ type: 'set_status', message: 'No definition found' });
          return;
        }
        handleOpenLocation(first);
      } catch {
        dispatch({ type: 'set_status', message: 'Definition lookup failed' });
      }
    },
    [api, handleOpenLocation, projectId, state.filePath, worktreeId],
  );

  const handleHover = useCallback(
    async (line: number, character: number, content: string): Promise<LSPHoverResultDTO | null> => {
      if (!api || !projectId || !state.filePath) return null;
      try {
        const res = await api.queries.lspHover(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content,
          line,
          character,
        });
        if (!res.hover?.contents?.trim()) return null;
        return res.hover;
      } catch {
        return null;
      }
    },
    [api, projectId, state.filePath, worktreeId],
  );

  const handleSignatureHelp = useCallback(
    async (line: number, character: number, content: string): Promise<LSPSignatureHelpDTO | null> => {
      if (!api || !projectId || !state.filePath) return null;
      try {
        const res = await api.queries.lspSignatureHelp(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content,
          line,
          character,
        });
        return res.signature ?? null;
      } catch {
        return null;
      }
    },
    [api, projectId, state.filePath, worktreeId],
  );

  const handleSearchWorktree = useCallback(
    async (queryText: string) => {
      const q = queryText.trim();
      dispatch({ type: 'set_search_query', query: queryText });
      if (!q || !api || !projectId) {
        dispatch({ type: 'set_search_results', matches: [], truncated: false });
        return;
      }
      dispatch({ type: 'set_search_loading', loading: true });
      try {
        const res = await api.queries.searchFiles(projectId, q, worktreeId, 150);
        dispatch({
          type: 'set_search_results',
          matches: res.matches ?? [],
          truncated: Boolean(res.truncated),
        });
      } catch {
        dispatch({ type: 'set_search_results', matches: [], truncated: false });
      }
    },
    [api, projectId, worktreeId],
  );

  const handleJumpToMatch = useCallback(
    (match: SearchMatchDTO) => {
      if (match.path !== state.filePath && onSelectFile) {
        onSelectFile(match.path);
      }
      dispatch({ type: 'jump_to', path: match.path, line: match.line, col: match.column });
    },
    [onSelectFile, state.filePath],
  );

  const dirtyByPath = useMemo(() => {
    const out: Record<string, boolean> = {};
    for (const [p, entry] of Object.entries(state.buffersByPath)) {
      if (entry.dirty) out[p] = true;
    }
    return out;
  }, [state.buffersByPath]);

  // An update must not close a window with drafts, and they live only here.
  const editorId = useId();
  useEffect(() => setUnsavedFiles(editorId, Object.keys(dirtyByPath)), [dirtyByPath, editorId]);
  useEffect(() => () => setUnsavedFiles(editorId, []), [editorId]);

  const errorCountByPath = useMemo(() => {
    const out: Record<string, number> = {};
    for (const [p, entry] of Object.entries(state.buffersByPath)) {
      const errs = entry.diagnostics.filter((d) => d.severity === 1).length;
      if (errs > 0) out[p] = errs;
    }
    return out;
  }, [state.buffersByPath]);

  return {
    state,
    dispatch,
    dirtyByPath,
    errorCountByPath,
    isSaving: saveMutation.isPending,
    handleSave,
    saveBuffersByPaths,
    handleComplete,
    handleDefinition,
    handleOpenLocation,
    handleHover,
    handleSignatureHelp,
    handleSearchWorktree,
    handleJumpToMatch,
  };
}
