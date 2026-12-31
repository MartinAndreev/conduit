import { useCallback, useEffect, useId, useMemo, useReducer, useRef, useState, useSyncExternalStore } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import { pushErrorToast, pushToast } from '@/shared/ui/toast';
import type {
  FileContentDTO,
  LSPCodeActionDTO,
  LSPDiagnosticDTO,
  LSPDocumentSymbolDTO,
  LSPHoverResultDTO,
  LSPLocationDTO,
  LSPRangeDTO,
  LSPSignatureHelpDTO,
  LSPSyncResultDTO,
  SearchMatchDTO,
  SearchOptionsDTO,
} from '@/shared/api/types';
import { setUnsavedFiles } from '@/shared/lib/unsavedFiles';
import { createEditorQueries } from '../api/queries';
import { createEditorCommands } from '../api/commands';
import { getPluginServers, onPluginServersChange } from '../plugins/registry';
import {
  detectDocumentMeta,
  evictCachedEditorTab,
  type DocumentIndentMeta,
} from '../lib/editorCache';

const FONT_SIZE_KEY = 'conduit.editor.fontSize';
const FORMAT_ON_SAVE_KEY = 'conduit.editor.formatOnSave';

function readStoredFontSize(): number {
  try {
    const raw = window.localStorage.getItem(FONT_SIZE_KEY);
    const n = raw ? parseInt(raw, 10) : 12;
    if (Number.isFinite(n) && n >= 10 && n <= 22) return n;
  } catch {
    // ignore storage errors
  }
  return 12;
}

function readStoredFormatOnSave(): boolean {
  try {
    return window.localStorage.getItem(FORMAT_ON_SAVE_KEY) === 'true';
  } catch {
    return false;
  }
}

export interface TabBufferEntry {
  draft: string;
  savedContent: string;
  contentHash?: string;
  dirty: boolean;
  diagnostics: LSPDiagnosticDTO[];
}

export interface MissingServer {
  id: string;
  name: string;
  installHint: string;
}

export interface DiskConflictState {
  path: string;
  current: FileContentDTO;
  reason: string;
}

export interface NavLocation {
  path: string;
  line: number;
  col: number;
}

export interface CodeEditorState {
  filePath: string;
  draft: string;
  savedContent: string;
  contentHash: string;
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
  replaceOpen: boolean;
  searchQuery: string;
  replaceQuery: string;
  searchOptions: SearchOptionsDTO;
  searchMatches: SearchMatchDTO[];
  searchTruncated: boolean;
  searching: boolean;
  replacing: boolean;
  diskConflict: DiskConflictState | null;
  jumpTarget: { path?: string; line: number; col: number; nonce: number } | null;
  statusMessage: string | null;
}

export type CodeEditorAction =
  | { type: 'load_file'; path: string; content: string; contentHash?: string; force?: boolean }
  | { type: 'evict_buffer'; path: string }
  | { type: 'set_draft'; content: string }
  /** Text that a tool made from `from`. It is dropped when the user has typed since. */
  | { type: 'replace_draft'; path: string; from: string; content: string }
  /** The file has changed on disk. Unsaved text stays, unless the new text was made from it (`from`). */
  | { type: 'update_buffer_external'; path: string; from?: string; content: string; contentHash?: string }
  | { type: 'mark_saved'; path?: string; content: string; contentHash?: string }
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
  | { type: 'toggle_search'; open?: boolean; replace?: boolean }
  | { type: 'set_search_query'; query: string }
  | { type: 'set_replace_query'; query: string }
  | { type: 'set_search_options'; patch: Partial<SearchOptionsDTO> }
  | { type: 'set_search_loading'; loading: boolean }
  | { type: 'set_replacing'; replacing: boolean }
  | { type: 'set_search_results'; matches: SearchMatchDTO[]; truncated: boolean }
  | { type: 'set_disk_conflict'; conflict: DiskConflictState | null }
  | { type: 'jump_to'; path?: string; line: number; col?: number }
  | { type: 'set_status'; message: string | null };

export const initialCodeEditorState: CodeEditorState = {
  filePath: '',
  draft: '',
  savedContent: '',
  contentHash: '',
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
  replaceOpen: false,
  searchQuery: '',
  replaceQuery: '',
  searchOptions: {
    case_sensitive: false,
    regex: false,
    whole_word: false,
    include_glob: '',
    exclude_glob: '',
  },
  searchMatches: [],
  searchTruncated: false,
  searching: false,
  replacing: false,
  diskConflict: null,
  jumpTarget: null,
  statusMessage: null,
};

export function codeEditorReducer(state: CodeEditorState, action: CodeEditorAction): CodeEditorState {
  switch (action.type) {
    case 'load_file': {
      const existing = state.buffersByPath[action.path];
      const keepUnsavedDraft = !action.force && Boolean(existing && existing.dirty);
      const nextDraft = keepUnsavedDraft ? existing.draft : action.content;
      const nextSaved = action.content;
      const nextHash = keepUnsavedDraft
        ? (existing?.contentHash ?? action.contentHash ?? '')
        : (action.contentHash ?? existing?.contentHash ?? '');
      const nextDirty = nextDraft !== nextSaved;
      const nextDiags = existing?.diagnostics ?? [];
      return {
        ...state,
        filePath: action.path,
        draft: nextDraft,
        savedContent: nextSaved,
        contentHash: nextHash,
        dirty: nextDirty,
        diagnostics: nextDiags,
        diskConflict: action.force ? null : state.diskConflict?.path === action.path ? state.diskConflict : null,
        buffersByPath: {
          ...state.buffersByPath,
          [action.path]: {
            draft: nextDraft,
            savedContent: nextSaved,
            contentHash: nextHash,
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
    case 'replace_draft': {
      const existing = state.buffersByPath[action.path];
      if (!existing || existing.draft !== action.from) return state;
      if (state.filePath === action.path) {
        return codeEditorReducer(state, { type: 'set_draft', content: action.content });
      }
      return {
        ...state,
        buffersByPath: {
          ...state.buffersByPath,
          [action.path]: {
            ...existing,
            draft: action.content,
            dirty: action.content !== existing.savedContent,
          },
        },
      };
    }
    case 'update_buffer_external': {
      const existing = state.buffersByPath[action.path];
      if (existing?.dirty && existing.draft !== action.from) return state;
      const nextBuffers = existing
        ? {
            ...state.buffersByPath,
            [action.path]: {
              ...existing,
              draft: action.content,
              savedContent: action.content,
              contentHash: action.contentHash ?? existing.contentHash,
              dirty: false,
            },
          }
        : state.buffersByPath;
      if (state.filePath === action.path) {
        return {
          ...state,
          draft: action.content,
          savedContent: action.content,
          contentHash: action.contentHash ?? state.contentHash,
          dirty: false,
          buffersByPath: {
            ...nextBuffers,
            [action.path]: {
              draft: action.content,
              savedContent: action.content,
              contentHash: action.contentHash ?? state.contentHash,
              dirty: false,
              diagnostics: state.diagnostics,
            },
          },
        };
      }
      return { ...state, buffersByPath: nextBuffers };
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
          contentHash: '',
          dirty: false,
          diagnostics: [],
          diskConflict: null,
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
              contentHash: state.contentHash,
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
      const path = action.path ?? state.filePath;
      if (path !== state.filePath) {
        // The user went to another tab while the file was being saved.
        const buffer = state.buffersByPath[path];
        if (!buffer) return state;
        return {
          ...state,
          buffersByPath: {
            ...state.buffersByPath,
            [path]: {
              ...buffer,
              savedContent: action.content,
              contentHash: action.contentHash ?? buffer.contentHash,
              dirty: buffer.draft !== action.content,
            },
          },
        };
      }
      const nextDirty = state.draft !== action.content;
      const nextHash = action.contentHash ?? state.contentHash;
      const nextBuffers = state.filePath
        ? {
            ...state.buffersByPath,
            [state.filePath]: {
              draft: state.draft,
              savedContent: action.content,
              contentHash: nextHash,
              dirty: nextDirty,
              diagnostics: state.diagnostics,
            },
          }
        : state.buffersByPath;
      return {
        ...state,
        savedContent: action.content,
        contentHash: nextHash,
        dirty: nextDirty,
        diskConflict: null,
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
              contentHash: state.contentHash,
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
    case 'toggle_search': {
      const nextOpen = action.open !== undefined ? action.open : !state.searchOpen;
      const nextReplace =
        action.replace !== undefined ? action.replace : nextOpen ? state.replaceOpen : false;
      return { ...state, searchOpen: nextOpen, replaceOpen: nextReplace };
    }
    case 'set_search_query':
      return { ...state, searchQuery: action.query };
    case 'set_replace_query':
      return { ...state, replaceQuery: action.query };
    case 'set_search_options':
      return { ...state, searchOptions: { ...state.searchOptions, ...action.patch } };
    case 'set_search_loading':
      return { ...state, searching: action.loading };
    case 'set_replacing':
      return { ...state, replacing: action.replacing };
    case 'set_search_results':
      return {
        ...state,
        searching: false,
        searchMatches: action.matches,
        searchTruncated: action.truncated,
      };
    case 'set_disk_conflict':
      return { ...state, diskConflict: action.conflict };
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

  // Persistent editor preferences (font size, format-on-save) & per-file indent override.
  const [fontSize, setFontSizeState] = useState<number>(readStoredFontSize);
  const [formatOnSave, setFormatOnSaveState] = useState<boolean>(readStoredFormatOnSave);
  const [indentOverrides, setIndentOverrides] = useState<Record<string, DocumentIndentMeta>>({});

  // Phase 3 LSP interactive states (references, code actions, symbols, rename).
  const [references, setReferences] = useState<LSPLocationDTO[]>([]);
  const [referencesOpen, setReferencesOpen] = useState(false);
  const [loadingReferences, setLoadingReferences] = useState(false);
  const [codeActions, setCodeActions] = useState<LSPCodeActionDTO[]>([]);
  const [codeActionsOpen, setCodeActionsOpen] = useState(false);
  const [symbols, setSymbols] = useState<LSPDocumentSymbolDTO[]>([]);
  const [loadingSymbols, setLoadingSymbols] = useState(false);
  const [formatting, setFormatting] = useState(false);
  const [renaming, setRenaming] = useState(false);

  // Back / Forward navigation history stack.
  const navStackRef = useRef<{ entries: NavLocation[]; index: number }>({ entries: [], index: -1 });

  const tabCacheScope = `${projectId ?? 'local'}:${worktreeId ?? 'root'}`;

  const setFontSize = useCallback((next: number) => {
    const clamped = Math.min(22, Math.max(10, next));
    setFontSizeState(clamped);
    try {
      window.localStorage.setItem(FONT_SIZE_KEY, String(clamped));
    } catch {
      // ignore
    }
  }, []);

  const toggleFormatOnSave = useCallback(() => {
    setFormatOnSaveState((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(FORMAT_ON_SAVE_KEY, String(next));
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const detectedIndent = useMemo(
    () => detectDocumentMeta(state.draft, state.filePath),
    [state.draft, state.filePath],
  );
  const indentMeta: DocumentIndentMeta = useMemo(
    () => indentOverrides[state.filePath] ?? detectedIndent,
    [detectedIndent, indentOverrides, state.filePath],
  );

  const cycleIndent = useCallback(() => {
    if (!state.filePath) return;
    setIndentOverrides((prev) => {
      const cur = prev[state.filePath] ?? detectedIndent;
      let next: DocumentIndentMeta;
      if (cur.indentMode === 'spaces' && cur.tabSize === 2) {
        next = { ...cur, indentMode: 'spaces', tabSize: 4 };
      } else if (cur.indentMode === 'spaces' && cur.tabSize === 4) {
        next = { ...cur, indentMode: 'tabs', tabSize: 4 };
      } else {
        next = { ...cur, indentMode: 'spaces', tabSize: 2 };
      }
      return { ...prev, [state.filePath]: next };
    });
  }, [detectedIndent, state.filePath]);

  const api = useMemo(
    () =>
      transport
        ? { queries: createEditorQueries(transport), commands: createEditorCommands(transport) }
        : null,
    [transport],
  );

  // Sync local buffer whenever the daemon `file` prop itself changes (path/content/hash).
  const lastFilePropRef = useRef<{ path: string; content: string; hash: string } | null>(null);
  useEffect(() => {
    if (!file || file.preview !== 'text') return;
    const propContent = file.content ?? '';
    const propHash = file.content_hash ?? '';
    const prev = lastFilePropRef.current;
    const propChanged =
      !prev || prev.path !== file.path || prev.content !== propContent || prev.hash !== propHash;
    if (!propChanged) return;
    lastFilePropRef.current = { path: file.path, content: propContent, hash: propHash };
    if (file.path !== state.filePath || (!state.dirty && propContent !== state.savedContent)) {
      dispatch({
        type: 'load_file',
        path: file.path,
        content: propContent,
        contentHash: file.content_hash,
      });
    }
  }, [file?.path, file?.content, file?.content_hash, file?.preview, state.dirty, state.filePath, state.savedContent]);

  // Debounced LSP document sync for live compiler diagnostics.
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

  // Load document outline symbols when LSP becomes ready for the active file (for Breadcrumbs & ⌘⇧O).
  useEffect(() => {
    if (!api || !projectId || !state.filePath || !state.lspAvailable) {
      setSymbols([]);
      return;
    }
    let cancelled = false;
    void api.queries
      .lspSymbols(projectId, {
        worktree_id: worktreeId,
        path: state.filePath,
        content: state.draft,
      })
      .then((res) => {
        if (!cancelled) setSymbols(res.symbols ?? []);
      })
      .catch(() => {
        if (!cancelled) setSymbols([]);
      });
    return () => {
      cancelled = true;
    };
    // Intentionally refresh symbols when file switches or LSP finishes syncing saved content.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, projectId, worktreeId, state.filePath, state.lspAvailable, state.savedContent]);

  const recordNavPoint = useCallback((loc: NavLocation) => {
    const stack = navStackRef.current;
    const cur = stack.entries[stack.index];
    if (cur && cur.path === loc.path && Math.abs(cur.line - loc.line) <= 1) return;
    const trimmed = stack.entries.slice(0, stack.index + 1);
    trimmed.push(loc);
    if (trimmed.length > 50) trimmed.shift();
    navStackRef.current = { entries: trimmed, index: trimmed.length - 1 };
  }, []);

  const navigateBack = useCallback(() => {
    const stack = navStackRef.current;
    if (stack.index <= 0) return;
    stack.index -= 1;
    const target = stack.entries[stack.index];
    if (!target) return;
    if (target.path !== state.filePath && onSelectFile) {
      onSelectFile(target.path);
    }
    dispatch({ type: 'jump_to', path: target.path, line: target.line, col: target.col });
  }, [onSelectFile, state.filePath]);

  const navigateForward = useCallback(() => {
    const stack = navStackRef.current;
    if (stack.index < 0 || stack.index >= stack.entries.length - 1) return;
    stack.index += 1;
    const target = stack.entries[stack.index];
    if (!target) return;
    if (target.path !== state.filePath && onSelectFile) {
      onSelectFile(target.path);
    }
    dispatch({ type: 'jump_to', path: target.path, line: target.line, col: target.col });
  }, [onSelectFile, state.filePath]);

  const filePathRef = useRef(state.filePath);
  filePathRef.current = state.filePath;

  const saveMutation = useMutation({
    // A conflict has its own bar above the text.
    meta: { suppressErrorToast: true },
    mutationFn: async ({
      contentToSave,
      forceOverwrite,
    }: {
      contentToSave: string;
      forceOverwrite?: boolean;
    }) => {
      const path = state.filePath;
      if (!api || !projectId || !path) throw new Error('Daemon unavailable');
      let finalContent = contentToSave;
      if (formatOnSave && state.lspAvailable && !forceOverwrite) {
        try {
          const fmt = await api.queries.lspFormat(projectId, {
            worktree_id: worktreeId,
            path: state.filePath,
            content: contentToSave,
            tab_size: indentMeta.tabSize,
            insert_spaces: indentMeta.indentMode === 'spaces',
          });
          if (fmt.changed && fmt.formatted) {
            finalContent = fmt.formatted;
            dispatch({ type: 'replace_draft', path, from: contentToSave, content: finalContent });
          }
        } catch {
          // Format failure must never block saving the user's file.
        }
      }

      const saved = await api.commands.saveFile(projectId, {
        worktree_id: worktreeId,
        path: state.filePath,
        content: finalContent,
        expected_hash: forceOverwrite ? undefined : state.contentHash || undefined,
      });

      // Immediately notify LSP of save for fresh diagnostics.
      void api.commands
        .syncLspDocument(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content: saved.content ?? finalContent,
          saved: true,
        })
        .then((res) => {
          if (filePathRef.current === path) dispatch(lspSyncAction(res));
        })
        .catch(() => {});
      return { path, content: saved.content ?? finalContent, content_hash: saved.content_hash };
    },
    onSuccess: (saved) => {
      dispatch({
        type: 'mark_saved',
        path: saved.path,
        content: saved.content,
        contentHash: saved.content_hash,
      });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-content'] });
    },
    onError: (err) => {
      if (err instanceof DaemonAPIError && err.status === 409 && err.code === 'file_conflict') {
        const body = err.data as { current?: FileContentDTO; error?: string } | undefined;
        if (body?.current) {
          if (body.current.path !== state.filePath) {
            pushErrorToast('Save failed', `${body.current.path} has changed on disk. Open it and save again to choose a version.`);
            return;
          }
          dispatch({
            type: 'set_disk_conflict',
            conflict: {
              path: state.filePath,
              current: body.current,
              reason: body.error || `${state.filePath} was modified on disk`,
            },
          });
          dispatch({ type: 'set_status', message: 'Conflict: file changed on disk' });
          return;
        }
      }
      pushErrorToast(err, 'Save failed');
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
    saveMutation.mutate({ contentToSave: state.draft });
  }, [api, projectId, saveMutation, state.draft, state.filePath]);

  const handleOverwriteDisk = useCallback(() => {
    if (!state.filePath || saveMutation.isPending) return;
    saveMutation.mutate({ contentToSave: state.draft, forceOverwrite: true });
  }, [saveMutation, state.draft, state.filePath]);

  const handleReloadFromDisk = useCallback(() => {
    const conflict = state.diskConflict;
    if (!conflict) return;
    evictCachedEditorTab(tabCacheScope, conflict.path);
    dispatch({
      type: 'load_file',
      path: conflict.path,
      content: conflict.current.content ?? '',
      contentHash: conflict.current.content_hash,
      force: true,
    });
    dispatch({ type: 'set_status', message: 'Reloaded latest version from disk' });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-content'] });
  }, [queryClient, state.diskConflict, tabCacheScope]);

  const evictBufferAndCache = useCallback(
    (relPath: string) => {
      evictCachedEditorTab(tabCacheScope, relPath);
      dispatch({ type: 'evict_buffer', path: relPath });
    },
    [tabCacheScope],
  );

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
          const saved = await api.commands.saveFile(projectId, {
            worktree_id: worktreeId,
            path: p,
            content,
            expected_hash: (p === state.filePath ? state.contentHash : state.buffersByPath[p]?.contentHash) || undefined,
          });
          dispatch({ type: 'mark_saved', path: p, content: saved.content ?? content, contentHash: saved.content_hash });
        }
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
        return true;
      } catch (err) {
        if (err instanceof DaemonAPIError && err.code === 'file_conflict') {
          pushErrorToast('Save failed', `${err.message}. Open it and save again to choose a version.`);
          return false;
        }
        dispatch({
          type: 'set_status',
          message: err instanceof Error ? `Save failed: ${err.message}` : 'Save failed',
        });
        return false;
      }
    },
    [api, projectId, queryClient, state.buffersByPath, state.contentHash, state.dirty, state.draft, state.filePath, worktreeId],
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
    (loc: LSPLocationDTO, fromLine?: number, fromCol?: number) => {
      const targetLine = (loc.range?.start?.line ?? 0) + 1;
      const targetCol = (loc.range?.start?.character ?? 0) + 1;
      if (loc.external || !loc.path) {
        dispatch({
          type: 'set_status',
          message: `External definition: ${loc.path || loc.uri}:${targetLine}`,
        });
        return;
      }
      if (state.filePath && fromLine) {
        recordNavPoint({ path: state.filePath, line: fromLine, col: fromCol ?? 1 });
      }
      recordNavPoint({ path: loc.path, line: targetLine, col: targetCol });
      if (loc.path !== state.filePath && onSelectFile) {
        onSelectFile(loc.path);
      }
      dispatch({ type: 'jump_to', path: loc.path, line: targetLine, col: targetCol });
    },
    [onSelectFile, recordNavPoint, state.filePath],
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
        handleOpenLocation(first, line + 1, character + 1);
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

  const handleFormat = useCallback(async () => {
    if (!api || !projectId || !state.filePath || formatting) return;
    setFormatting(true);
    try {
      const res = await api.queries.lspFormat(projectId, {
        worktree_id: worktreeId,
        path: state.filePath,
        content: state.draft,
        tab_size: indentMeta.tabSize,
        insert_spaces: indentMeta.indentMode === 'spaces',
      });
      if (res.changed) {
        dispatch({ type: 'replace_draft', path: state.filePath, from: state.draft, content: res.formatted });
        dispatch({ type: 'set_status', message: 'Formatted document' });
      } else {
        dispatch({ type: 'set_status', message: 'Document already formatted' });
      }
    } catch (err) {
      pushErrorToast('Format failed', err instanceof Error ? err.message : 'LSP formatting unavailable');
    } finally {
      setFormatting(false);
    }
  }, [api, formatting, indentMeta.indentMode, indentMeta.tabSize, projectId, state.draft, state.filePath, worktreeId]);

  const handleCodeActions = useCallback(
    async (range: LSPRangeDTO) => {
      if (!api || !projectId || !state.filePath) return;
      try {
        const lineDiags = state.diagnostics.filter(
          (d) =>
            (d.range?.start?.line ?? 0) <= range.end.line &&
            (d.range?.end?.line ?? 0) >= range.start.line,
        );
        const res = await api.queries.lspCodeActions(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content: state.draft,
          range,
          diagnostics: lineDiags,
        });
        const list = res.actions ?? [];
        setCodeActions(list);
        setCodeActionsOpen(true);
        if (list.length === 0) {
          dispatch({ type: 'set_status', message: 'No quick fixes available at cursor' });
        }
      } catch (err) {
        pushErrorToast('Code actions failed', err instanceof Error ? err.message : 'LSP unavailable');
      }
    },
    [api, projectId, state.diagnostics, state.draft, state.filePath, worktreeId],
  );

  /** The server changes the files on disk, so unsaved text in another tab would not get the change. */
  const hasUnsavedOthers = useCallback(
    (files: { path: string }[]): boolean => {
      const unsaved = files
        .map((f) => f.path)
        .filter((p) => p !== state.filePath && state.buffersByPath[p]?.dirty);
      if (unsaved.length === 0) return false;
      pushErrorToast('Nothing was changed', `Save ${unsaved.join(', ')} first, this changes it too.`);
      return true;
    },
    [state.buffersByPath, state.filePath],
  );

  const applyCodeAction = useCallback(
    async (action: LSPCodeActionDTO) => {
      setCodeActionsOpen(false);
      if (!action.edit?.files?.length) return;
      if (hasUnsavedOthers(action.edit.files)) return;
      let appliedOtherFiles = 0;
      for (const f of action.edit.files) {
        if (f.new_content === undefined) continue;
        if (f.path === state.filePath) {
          dispatch({ type: 'set_draft', content: f.new_content });
        } else if (api && projectId) {
          const saved = await api.commands.saveFile(projectId, {
            worktree_id: worktreeId,
            path: f.path,
            content: f.new_content,
          });
          evictCachedEditorTab(tabCacheScope, f.path);
          dispatch({
            type: 'update_buffer_external',
            path: f.path,
            content: f.new_content,
            contentHash: saved.content_hash,
          });
          appliedOtherFiles++;
        }
      }
      if (appliedOtherFiles > 0) {
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
      }
      dispatch({ type: 'set_status', message: `Applied: ${action.title}` });
    },
    [api, hasUnsavedOthers, projectId, queryClient, state.filePath, tabCacheScope, worktreeId],
  );

  const handleReferences = useCallback(
    async (line: number, character: number, content: string) => {
      if (!api || !projectId || !state.filePath) return;
      setLoadingReferences(true);
      setReferencesOpen(true);
      try {
        const res = await api.queries.lspReferences(projectId, {
          worktree_id: worktreeId,
          path: state.filePath,
          content,
          line,
          character,
          include_declaration: true,
        });
        setReferences(res.locations ?? []);
      } catch {
        setReferences([]);
      } finally {
        setLoadingReferences(false);
      }
    },
    [api, projectId, state.filePath, worktreeId],
  );

  const handleRenameSymbol = useCallback(
    async (line: number, character: number, newName: string): Promise<boolean> => {
      if (!api || !projectId || !state.filePath || renaming) return false;
      setRenaming(true);
      try {
        const request = {
          worktree_id: worktreeId,
          path: state.filePath,
          content: state.draft,
          line,
          character,
          new_name: newName,
        };
        const preview = await api.commands.lspRename(projectId, { ...request, apply: false });
        if (!preview.files?.length) {
          pushErrorToast('Nothing was changed', 'The language server cannot rename this.');
          return false;
        }
        if (hasUnsavedOthers(preview.files)) return false;
        const res = await api.commands.lspRename(projectId, { ...request, apply: true });
        for (const f of res.files ?? []) {
          if (f.new_content !== undefined) {
            evictCachedEditorTab(tabCacheScope, f.path);
            dispatch({
              type: 'update_buffer_external',
              path: f.path,
              from: f.path === state.filePath ? state.draft : undefined,
              content: f.new_content,
              contentHash: f.content_hash,
            });
          }
        }
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-content'] });
        void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
        pushToast({
          title: `Renamed symbol across ${res.files_modified} file${res.files_modified === 1 ? '' : 's'} (${res.edits_applied} edits)`,
          variant: 'success',
          durationMs: 3200,
        });
        return true;
      } catch (err) {
        pushErrorToast('Rename failed', err instanceof Error ? err.message : 'LSP rename failed');
        return false;
      } finally {
        setRenaming(false);
      }
    },
    [api, hasUnsavedOthers, projectId, queryClient, renaming, state.draft, state.filePath, tabCacheScope, worktreeId],
  );

  const refreshSymbols = useCallback(async () => {
    if (!api || !projectId || !state.filePath) return;
    setLoadingSymbols(true);
    try {
      const res = await api.queries.lspSymbols(projectId, {
        worktree_id: worktreeId,
        path: state.filePath,
        content: state.draft,
      });
      setSymbols(res.symbols ?? []);
    } catch {
      setSymbols([]);
    } finally {
      setLoadingSymbols(false);
    }
  }, [api, projectId, state.draft, state.filePath, worktreeId]);

  const handleSearchWorktree = useCallback(
    async (queryText: string, overrideOptions?: SearchOptionsDTO) => {
      const q = queryText.trim();
      const opts = overrideOptions ?? state.searchOptions;
      dispatch({ type: 'set_search_query', query: queryText });
      if (!q || !api || !projectId) {
        dispatch({ type: 'set_search_results', matches: [], truncated: false });
        return;
      }
      dispatch({ type: 'set_search_loading', loading: true });
      try {
        const res = await api.queries.searchFiles(projectId, q, worktreeId, 150, opts);
        dispatch({
          type: 'set_search_results',
          matches: res.matches ?? [],
          truncated: Boolean(res.truncated),
        });
      } catch {
        dispatch({ type: 'set_search_results', matches: [], truncated: false });
      }
    },
    [api, projectId, state.searchOptions, worktreeId],
  );

  const handleReplaceInFiles = useCallback(async () => {
    const q = state.searchQuery.trim();
    if (!q || !api || !projectId || state.replacing) return;
    dispatch({ type: 'set_replacing', replacing: true });
    try {
      const res = await api.commands.replaceInFiles(projectId, {
        worktree_id: worktreeId,
        query: q,
        replacement: state.replaceQuery,
        case_sensitive: state.searchOptions.case_sensitive,
        regex: state.searchOptions.regex,
        whole_word: state.searchOptions.whole_word,
        include_glob: state.searchOptions.include_glob,
        exclude_glob: state.searchOptions.exclude_glob,
      });
      for (const p of res.modified_paths ?? []) {
        evictCachedEditorTab(tabCacheScope, p);
      }
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-content'] });
      void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'file-diff'] });
      pushToast({
        title: `Replaced ${res.replacements} occurrence${res.replacements === 1 ? '' : 's'} in ${res.files_modified} file${res.files_modified === 1 ? '' : 's'}`,
        variant: 'success',
        durationMs: 3500,
      });
      // Re-run search to reflect remaining matches.
      await handleSearchWorktree(state.searchQuery);
    } catch (err) {
      pushErrorToast('Replace failed', err instanceof Error ? err.message : 'Search & replace failed');
    } finally {
      dispatch({ type: 'set_replacing', replacing: false });
    }
  }, [
    api,
    handleSearchWorktree,
    projectId,
    queryClient,
    state.replaceQuery,
    state.replacing,
    state.searchOptions,
    state.searchQuery,
    tabCacheScope,
    worktreeId,
  ]);

  const handleJumpToMatch = useCallback(
    (match: SearchMatchDTO) => {
      if (state.filePath) {
        recordNavPoint({ path: state.filePath, line: 1, col: 1 });
      }
      recordNavPoint({ path: match.path, line: match.line, col: match.column });
      if (match.path !== state.filePath && onSelectFile) {
        onSelectFile(match.path);
      }
      dispatch({ type: 'jump_to', path: match.path, line: match.line, col: match.column });
    },
    [onSelectFile, recordNavPoint, state.filePath],
  );

  const dirtyByPath = useMemo(() => {
    const out: Record<string, boolean> = {};
    for (const [p, entry] of Object.entries(state.buffersByPath)) {
      if (entry.dirty) out[p] = true;
    }
    return out;
  }, [state.buffersByPath]);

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
    tabCacheScope,
    fontSize,
    setFontSize,
    formatOnSave,
    toggleFormatOnSave,
    indentMeta,
    cycleIndent,
    dirtyByPath,
    errorCountByPath,
    isSaving: saveMutation.isPending,
    formatting,
    renaming,
    references,
    referencesOpen,
    setReferencesOpen,
    loadingReferences,
    codeActions,
    codeActionsOpen,
    setCodeActionsOpen,
    symbols,
    loadingSymbols,
    refreshSymbols,
    handleSave,
    handleOverwriteDisk,
    handleReloadFromDisk,
    evictBufferAndCache,
    saveBuffersByPaths,
    handleComplete,
    handleDefinition,
    handleOpenLocation,
    handleHover,
    handleSignatureHelp,
    handleFormat,
    handleCodeActions,
    applyCodeAction,
    handleReferences,
    handleRenameSymbol,
    handleSearchWorktree,
    handleReplaceInFiles,
    handleJumpToMatch,
    navigateBack,
    navigateForward,
  };
}
