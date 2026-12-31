import { useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Braces,
  Check,
  ChevronDown,
  ChevronRight,
  Columns2,
  Cpu,
  FileCode2,
  GitCompare,
  Lightbulb,
  Loader2,
  RefreshCw,
  Replace,
  Rows2,
  Save,
  Search,
  Sparkles,
  WrapText,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { HintTooltip } from '@/shared/ui/tooltip';
import { highlightSingleLine } from '@/shared/lib/highlight';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type {
  DiffLineDTO,
  FileContentDTO,
  FileDiffDTO,
  LSPDocumentSymbolDTO,
  Locale,
} from '@/shared/api/types';
import { useCodeEditor } from '../hooks/useCodeEditor';
import { usePluginLanguageName } from '../plugins/registry';
import type { EditorCursorStats } from '../lib/editorCache';
import { CodeMirrorEditor } from './CodeMirrorEditor';
import { GoToLineModal, RenameSymbolModal, SymbolPaletteModal } from './EditorModals';
import { EditorStatusBar } from './EditorStatusBar';
import { EditorTabBar } from './EditorTabBar';
import { MissingServerNotice } from './MissingServerNotice';

/** Another way to show a file, like the 3D view of a plugin. */
export interface FileViewer {
  id: string;
  title: string;
  /** `fallback` is a button that shows the file in another way. */
  render: (options: { fallback?: ReactNode }) => ReactNode;
}

export interface EditorExternalCommand {
  kind: 'search' | 'replace' | 'symbols' | 'go_to_line' | 'close_active_tab';
  nonce: number;
}

const TEXT_VIEW = 'text';
const NO_VIEWERS = () => [];

function findActiveSymbolPath(symbols: LSPDocumentSymbolDTO[], lineOneBased: number): string[] {
  const zeroLine = Math.max(0, lineOneBased - 1);
  for (const sym of symbols) {
    const start = sym.range?.start?.line ?? 0;
    const end = sym.range?.end?.line ?? start;
    if (zeroLine >= start && zeroLine <= end) {
      const nested = sym.children?.length ? findActiveSymbolPath(sym.children, lineOneBased) : [];
      return [sym.name, ...nested];
    }
  }
  return [];
}

export interface FileDiffViewerProps {
  /** The first viewer opens the file, and a text file can also be shown as text. */
  viewersFor?: (file: FileContentDTO) => FileViewer[];
  locale?: Locale;
  mode: 'file' | 'diff';
  onChangeMode?: (mode: 'file' | 'diff') => void;
  file: FileContentDTO | null;
  diff: FileDiffDTO | null;
  loading?: boolean;
  transport?: DaemonTransport | null;
  projectId?: string;
  worktreeId?: string;
  openFileTabs?: string[];
  activeFilePath?: string;
  jumpRequest?: { path: string; line: number; col?: number; nonce: number } | null;
  externalCommand?: EditorExternalCommand | null;
  onSelectFile?: (path: string) => void;
  onCloseFileTab?: (path: string) => void;
  onCloseOtherTabs?: (keepPath: string) => void;
}

export function FileDiffViewer({
  viewersFor = NO_VIEWERS,
  locale = 'en',
  mode,
  onChangeMode,
  file,
  diff,
  loading = false,
  transport,
  projectId,
  worktreeId,
  openFileTabs = [],
  activeFilePath,
  jumpRequest,
  externalCommand,
  onSelectFile,
  onCloseFileTab,
  onCloseOtherTabs,
}: FileDiffViewerProps) {
  const [diffLayout, setDiffLayout] = useState<'inline' | 'split'>('inline');
  const [pendingClose, setPendingClose] = useState<
    | { kind: 'single'; tabPath: string; dirtyPaths: string[] }
    | { kind: 'others'; keepPath: string; dirtyPaths: string[] }
    | null
  >(null);
  const [savingBeforeClose, setSavingBeforeClose] = useState(false);
  const [viewByPath, setViewByPath] = useState<Record<string, string>>({});
  const [cursorStats, setCursorStats] = useState<EditorCursorStats>({
    line: 1,
    col: 1,
    selectedChars: 0,
    cursorCount: 1,
  });
  const [goToLineOpen, setGoToLineOpen] = useState(false);
  const [symbolsOpen, setSymbolsOpen] = useState(false);
  const [renameModal, setRenameModal] = useState<{
    line: number;
    character: number;
    initialName: string;
  } | null>(null);
  const [showFilters, setShowFilters] = useState(false);

  const showView = (path: string, view: string) => setViewByPath((current) => ({ ...current, [path]: view }));
  const {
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
    isSaving,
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
  } = useCodeEditor({
    transport,
    projectId,
    worktreeId,
    file,
    onSelectFile,
  });
  const pluginLanguage = usePluginLanguageName(file?.path ?? '');

  const {
    wordWrap,
    dirty,
    diagnostics,
    diagnosticsOpen,
    lspAvailable,
    lspServerName,
    searchOpen,
    replaceOpen,
    searchQuery,
    replaceQuery,
    searchOptions,
    searchMatches,
    searchTruncated,
    searching,
    replacing,
    diskConflict,
    statusMessage,
  } = state;
  const activePath = mode === 'diff' ? diff?.path : file?.path;
  const viewers = file && file.preview !== 'not_file' ? viewersFor(file) : [];
  const wantedView = file ? viewByPath[file.path] : undefined;
  const viewer =
    wantedView === TEXT_VIEW && file?.preview === 'text'
      ? undefined
      : (viewers.find((item) => item.id === wantedView) ?? viewers[0]);
  const errorCount = diagnostics.filter((d) => d.severity === 1).length;
  const warnCount = diagnostics.filter((d) => d.severity === 2).length;

  const activeTabPath = activeFilePath ?? file?.path;
  const effectiveTabs =
    openFileTabs.length > 0 ? openFileTabs : activeTabPath ? [activeTabPath] : [];
  const hasAnyDirtyBuffer = Object.values(dirtyByPath).some(Boolean);

  const activeSymbolBreadcrumb = useMemo(
    () => (mode === 'file' ? findActiveSymbolPath(symbols, cursorStats.line) : []),
    [cursorStats.line, mode, symbols],
  );

  useEffect(() => {
    if (!jumpRequest) return;
    dispatch({
      type: 'jump_to',
      path: jumpRequest.path,
      line: jumpRequest.line,
      col: jumpRequest.col,
    });
  }, [dispatch, jumpRequest]);

  // Handle global keyboard shortcut commands forwarded from WorkbenchShell.
  useEffect(() => {
    if (!externalCommand) return;
    switch (externalCommand.kind) {
      case 'search':
        dispatch({ type: 'toggle_search', open: true, replace: false });
        break;
      case 'replace':
        dispatch({ type: 'toggle_search', open: true, replace: true });
        break;
      case 'symbols':
        setSymbolsOpen(true);
        void refreshSymbols();
        break;
      case 'go_to_line':
        setGoToLineOpen(true);
        break;
      case 'close_active_tab':
        if (activeTabPath) {
          handleCloseTab(activeTabPath);
        }
        break;
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [externalCommand?.nonce]);

  // A line can be shown only in the text.
  const jumpPath = state.jumpTarget && (state.jumpTarget.path ?? state.filePath);
  useEffect(() => {
    if (jumpPath) showView(jumpPath, TEXT_VIEW);
  }, [jumpPath, state.jumpTarget]);

  useEffect(() => {
    if (!hasAnyDirtyBuffer || typeof window === 'undefined') return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [hasAnyDirtyBuffer]);

  const commitClose = (target: NonNullable<typeof pendingClose>) => {
    if (target.kind === 'single') {
      evictBufferAndCache(target.tabPath);
      onCloseFileTab?.(target.tabPath);
    } else {
      for (const p of effectiveTabs) {
        if (p !== target.keepPath) evictBufferAndCache(p);
      }
      onCloseOtherTabs?.(target.keepPath);
    }
    setPendingClose(null);
  };

  const handleCloseTab = (tabPath: string) => {
    if (dirtyByPath[tabPath]) {
      setPendingClose({ kind: 'single', tabPath, dirtyPaths: [tabPath] });
      return;
    }
    evictBufferAndCache(tabPath);
    onCloseFileTab?.(tabPath);
  };

  const handleCloseOthers = (keepPath: string) => {
    const dirtyOthers = effectiveTabs.filter((p) => p !== keepPath && dirtyByPath[p]);
    if (dirtyOthers.length > 0) {
      setPendingClose({ kind: 'others', keepPath, dirtyPaths: dirtyOthers });
      return;
    }
    for (const p of effectiveTabs) {
      if (p !== keepPath) evictBufferAndCache(p);
    }
    onCloseOtherTabs?.(keepPath);
  };

  const handleSaveAndClose = async () => {
    if (!pendingClose || savingBeforeClose) return;
    setSavingBeforeClose(true);
    try {
      const ok = await saveBuffersByPaths(pendingClose.dirtyPaths);
      if (ok) {
        commitClose(pendingClose);
      }
    } finally {
      setSavingBeforeClose(false);
    }
  };

  const handleOpenDiffLineInSource = (lineNo?: number) => {
    if (!diff?.path || !lineNo || lineNo <= 0) return;
    onSelectFile?.(diff.path);
    onChangeMode?.('file');
    dispatch({ type: 'jump_to', path: diff.path, line: lineNo, col: 1 });
  };

  const toggleSearchOption = (key: 'case_sensitive' | 'whole_word' | 'regex') => {
    const nextOpts = { ...searchOptions, [key]: !searchOptions[key] };
    dispatch({ type: 'set_search_options', patch: { [key]: nextOpts[key] } });
    if (searchQuery.trim()) {
      void handleSearchWorktree(searchQuery, nextOpts);
    }
  };

  const isTextEditorVisible = mode === 'file' && Boolean(file) && file?.preview === 'text' && !viewer;
  const lineCount = state.draft ? state.draft.split('\n').length : file?.line_count ?? 1;

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* Multi-file Editor Tab Strip */}
      {mode === 'file' && effectiveTabs.length > 0 && onSelectFile && onCloseFileTab && (
        <EditorTabBar
          tabs={effectiveTabs}
          activePath={activeTabPath}
          dirtyByPath={dirtyByPath}
          errorCountByPath={errorCountByPath}
          onSelectTab={onSelectFile}
          onCloseTab={handleCloseTab}
          onCloseOtherTabs={onCloseOtherTabs ? handleCloseOthers : undefined}
        />
      )}

      {/* Unsaved Changes Confirmation Dialog */}
      {pendingClose && (
        <Dialog open onOpenChange={(next) => !next && setPendingClose(null)}>
          <DialogContent dismissible={!savingBeforeClose} className="gap-4 p-5">
            <div className="flex items-start gap-3">
              <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-amber-500/35 bg-amber-500/12 text-amber-300">
                <AlertTriangle className="h-4.5 w-4.5" />
              </div>
              <div className="min-w-0 space-y-1">
                <DialogTitle>
                  {pendingClose.kind === 'single'
                    ? 'Save changes before closing?'
                    : `Save changes to ${pendingClose.dirtyPaths.length} files before closing?`}
                </DialogTitle>
                <DialogDescription className="break-all">
                  {pendingClose.kind === 'single'
                    ? `${pendingClose.tabPath} has unsaved edits. Your changes will be lost if you close without saving.`
                    : `The following files have unsaved edits: ${pendingClose.dirtyPaths.join(', ')}`}
                </DialogDescription>
              </div>
            </div>
            <div className="flex items-center justify-end gap-2 pt-1">
              <Button
                size="sm"
                variant="ghost"
                disabled={savingBeforeClose}
                onClick={() => setPendingClose(null)}
              >
                Cancel
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={savingBeforeClose}
                className="border-rose-500/40 text-rose-300 hover:bg-rose-500/15 hover:text-rose-200"
                onClick={() => commitClose(pendingClose)}
              >
                Discard
              </Button>
              <Button
                size="sm"
                disabled={savingBeforeClose}
                onClick={() => void handleSaveAndClose()}
              >
                {savingBeforeClose ? (
                  <>
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    <span>Saving…</span>
                  </>
                ) : (
                  <>
                    <Save className="h-3.5 w-3.5" />
                    <span>Save &amp; Close</span>
                  </>
                )}
              </Button>
            </div>
          </DialogContent>
        </Dialog>
      )}

      {/* Go to Line (⌃G), Go to Symbol (⌘⇧O), and Rename Symbol (F2) Modals */}
      <GoToLineModal
        open={goToLineOpen}
        maxLine={lineCount}
        currentLine={cursorStats.line}
        onOpenChange={setGoToLineOpen}
        onJump={(line, col) => dispatch({ type: 'jump_to', line, col })}
      />
      <SymbolPaletteModal
        open={symbolsOpen}
        loading={loadingSymbols}
        symbols={symbols}
        onOpenChange={setSymbolsOpen}
        onSelectSymbol={(line, col) => dispatch({ type: 'jump_to', line, col })}
      />
      <RenameSymbolModal
        open={Boolean(renameModal)}
        initialName={renameModal?.initialName ?? ''}
        busy={renaming}
        onOpenChange={(open) => !open && setRenameModal(null)}
        onConfirm={(newName) => {
          if (!renameModal) return;
          void handleRenameSymbol(renameModal.line, renameModal.character, newName).then((ok) => {
            if (ok) setRenameModal(null);
          });
        }}
      />

      {/* File / Diff Header */}
      <div className="flex items-center justify-between gap-2 border-b border-border/80 bg-panel/50 px-3 py-1.5">
        <div className="flex items-center gap-1.5 min-w-0">
          {mode === 'file' && (
            <div className="hidden sm:inline-flex items-center gap-0.5 mr-0.5">
              <HintTooltip label="Navigate Back (⌃-)">
                <button
                  type="button"
                  aria-label="Navigate back"
                  onClick={navigateBack}
                  className="rounded p-0.5 text-muted-foreground hover:bg-accent/60 hover:text-foreground cursor-pointer"
                >
                  <ArrowLeft className="h-3 w-3" />
                </button>
              </HintTooltip>
              <HintTooltip label="Navigate Forward (⌃⇧-)">
                <button
                  type="button"
                  aria-label="Navigate forward"
                  onClick={navigateForward}
                  className="rounded p-0.5 text-muted-foreground hover:bg-accent/60 hover:text-foreground cursor-pointer"
                >
                  <ArrowRight className="h-3 w-3" />
                </button>
              </HintTooltip>
            </div>
          )}

          {mode === 'diff' ? (
            <GitCompare className="h-3.5 w-3.5 shrink-0 text-amber-400" />
          ) : (
            <FileCode2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
          )}
          <span className="truncate font-mono text-[11.5px] text-foreground/95">
            {activePath || 'Select a file or change from Inspector'}
          </span>
          {mode === 'file' && Boolean(file) && dirty && (
            <span className="h-2 w-2 shrink-0 rounded-full bg-amber-400" title="Unsaved changes" />
          )}

          {mode === 'diff' && diff && (
            <div className="flex items-center gap-1 shrink-0 font-mono text-[10px]">
              <Badge variant="success">+{diff.additions}</Badge>
              <Badge variant="destructive">-{diff.deletions}</Badge>
              {diff.truncated && (
                <Badge variant="warning" title="Diff output was truncated for display">
                  Truncated
                </Badge>
              )}
            </div>
          )}
          {mode === 'file' && file && !viewer && (
            <Badge variant="secondary" className="shrink-0 font-mono text-[10px]">
              {pluginLanguage ?? file.language} · {file.line_count}L
            </Badge>
          )}
          {mode === 'file' && lspAvailable && (
            <HintTooltip label="Toggle LSP diagnostics drawer">
              <button
                type="button"
                onClick={() => dispatch({ type: 'toggle_diagnostics' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[10px] cursor-pointer transition-colors shrink-0',
                  errorCount > 0
                    ? 'border-rose-500/40 bg-rose-500/15 text-rose-200'
                    : warnCount > 0
                      ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                      : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300',
                )}
              >
                <Cpu className="h-2.5 w-2.5" />
                <span>{lspServerName || 'LSP'}</span>
                {errorCount > 0 && <span>· {errorCount}E</span>}
                {warnCount > 0 && <span>· {warnCount}W</span>}
              </button>
            </HintTooltip>
          )}
          {statusMessage && (
            <span className="hidden lg:inline text-[10.5px] text-muted-foreground truncate">{statusMessage}</span>
          )}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {mode === 'file' && file && viewers.length + Number(file.preview === 'text') > 1 && (
            <div className="inline-flex rounded border border-border bg-background/70 p-0.5 text-[10.5px]">
              {[
                ...viewers,
                ...(file.preview === 'text' ? [{ id: TEXT_VIEW, title: t(locale, 'plugins.file.asText') }] : []),
              ].map(({ id, title }) => {
                const active = id === (viewer?.id ?? TEXT_VIEW);
                return (
                  <button
                    key={id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => showView(file.path, id)}
                    className={cn(
                      'max-w-32 cursor-pointer truncate rounded px-2 py-0.5',
                      active ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {title}
                  </button>
                );
              })}
            </div>
          )}

          {isTextEditorVisible && lspAvailable && (
            <div className="hidden md:inline-flex items-center gap-1">
              <HintTooltip label="Format document (⇧⌥F)">
                <button
                  type="button"
                  aria-label="Format document"
                  disabled={formatting}
                  onClick={() => void handleFormat()}
                  className="inline-flex items-center gap-1 rounded border border-border bg-background/70 px-1.5 py-0.5 text-[10.5px] text-muted-foreground hover:text-foreground cursor-pointer disabled:opacity-50"
                >
                  {formatting ? <Loader2 className="h-3 w-3 animate-spin" /> : <Sparkles className="h-3 w-3" />}
                  <span className="hidden xl:inline">Format</span>
                </button>
              </HintTooltip>
              <HintTooltip label="Quick Fix / Code Actions (⌘.)">
                <button
                  type="button"
                  aria-label="Code actions"
                  onClick={() =>
                    void handleCodeActions({
                      start: { line: Math.max(0, cursorStats.line - 1), character: Math.max(0, cursorStats.col - 1) },
                      end: { line: Math.max(0, cursorStats.line - 1), character: Math.max(0, cursorStats.col - 1) },
                    })
                  }
                  className="inline-flex items-center gap-1 rounded border border-border bg-background/70 px-1.5 py-0.5 text-[10.5px] text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  <Lightbulb className="h-3 w-3" />
                </button>
              </HintTooltip>
              <HintTooltip label="Go to Symbol (⌘⇧O)">
                <button
                  type="button"
                  aria-label="Go to symbol"
                  onClick={() => {
                    setSymbolsOpen(true);
                    void refreshSymbols();
                  }}
                  className="inline-flex items-center gap-1 rounded border border-border bg-background/70 px-1.5 py-0.5 text-[10.5px] text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  <Braces className="h-3 w-3" />
                </button>
              </HintTooltip>
            </div>
          )}

          {isTextEditorVisible && (
            <HintTooltip label="Save file (⌘S)">
              <Button
                size="sm"
                variant={dirty ? 'default' : 'outline'}
                disabled={!dirty || isSaving}
                onClick={handleSave}
                className="h-6 px-2 text-[10.5px]"
              >
                {isSaving ? (
                  <Loader2 className="h-3 w-3 animate-spin" />
                ) : !dirty && statusMessage?.toLowerCase().includes('saved') ? (
                  <Check className="h-3 w-3 text-emerald-400" />
                ) : (
                  <Save className="h-3 w-3" />
                )}
                <span>
                  {isSaving
                    ? 'Saving…'
                    : !dirty && statusMessage?.toLowerCase().includes('saved')
                      ? 'Saved'
                      : 'Save'}
                </span>
              </Button>
            </HintTooltip>
          )}

          {projectId && (
            <HintTooltip label="Search & Replace across worktree (⌘⇧F)">
              <button
                type="button"
                onClick={() => dispatch({ type: 'toggle_search' })}
                aria-label="Search worktree files"
                aria-pressed={searchOpen}
                className={cn(
                  'inline-flex items-center gap-1 rounded border border-border px-1.5 py-0.5 text-[10.5px] cursor-pointer transition-colors',
                  searchOpen
                    ? 'bg-accent text-foreground'
                    : 'bg-background/70 text-muted-foreground hover:text-foreground',
                )}
              >
                <Search className="h-3 w-3" />
                <span className="hidden md:inline">Search</span>
              </button>
            </HintTooltip>
          )}

          {onChangeMode && (file || diff) && (
            <div className="inline-flex rounded border border-border bg-background/70 p-0.5 text-[10.5px]">
              <button
                type="button"
                onClick={() => onChangeMode('file')}
                className={cn(
                  'rounded px-2 py-0.5 cursor-pointer',
                  mode === 'file' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                Source
              </button>
              <button
                type="button"
                onClick={() => onChangeMode('diff')}
                className={cn(
                  'rounded px-2 py-0.5 cursor-pointer',
                  mode === 'diff' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                Diff
              </button>
            </div>
          )}

          {(file || diff) && !(mode === 'file' && viewer) && (
            <HintTooltip label={wordWrap ? 'Disable word wrap' : 'Enable word wrap'}>
              <button
                type="button"
                aria-label="Toggle word wrap"
                aria-pressed={wordWrap}
                onClick={() => dispatch({ type: 'toggle_word_wrap' })}
                className={cn(
                  'inline-flex items-center gap-1 rounded border border-border px-1.5 py-0.5 text-[10.5px] cursor-pointer transition-colors',
                  wordWrap
                    ? 'bg-accent text-foreground'
                    : 'bg-background/70 text-muted-foreground hover:text-foreground',
                )}
              >
                <WrapText className="h-3 w-3" />
                <span className="hidden sm:inline">Wrap</span>
              </button>
            </HintTooltip>
          )}

          {mode === 'diff' && diff && (
            <div className="inline-flex rounded border border-border bg-background/70 p-0.5">
              <HintTooltip label="Inline diff">
                <button
                  type="button"
                  aria-label="Inline diff"
                  onClick={() => setDiffLayout('inline')}
                  className={cn(
                    'rounded p-1 cursor-pointer',
                    diffLayout === 'inline' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Rows2 className="h-3 w-3" />
                </button>
              </HintTooltip>
              <HintTooltip label="Side-by-side diff">
                <button
                  type="button"
                  aria-label="Side-by-side diff"
                  onClick={() => setDiffLayout('split')}
                  className={cn(
                    'rounded p-1 cursor-pointer',
                    diffLayout === 'split' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  <Columns2 className="h-3 w-3" />
                </button>
              </HintTooltip>
            </div>
          )}
        </div>
      </div>

      {/* Breadcrumbs Bar (File path segments + active LSP symbol) */}
      {isTextEditorVisible && file?.path && (
        <div className="flex items-center gap-1 overflow-x-auto border-b border-border/50 bg-panel/30 px-3 py-0.5 font-mono text-[10.5px] text-muted-foreground no-scrollbar">
          {file.path.split('/').map((seg, idx, arr) => (
            <span key={`${seg}-${idx}`} className="inline-flex items-center gap-1 shrink-0">
              {idx > 0 && <ChevronRight className="h-2.5 w-2.5 opacity-50" />}
              <span className={idx === arr.length - 1 ? 'text-foreground/90' : ''}>{seg}</span>
            </span>
          ))}
          {activeSymbolBreadcrumb.map((sym, idx) => (
            <button
              key={`${sym}-${idx}`}
              type="button"
              onClick={() => {
                setSymbolsOpen(true);
                void refreshSymbols();
              }}
              className="inline-flex items-center gap-1 shrink-0 text-violet-300/90 hover:text-violet-200 cursor-pointer"
            >
              <ChevronRight className="h-2.5 w-2.5 opacity-50" />
              <span>{sym}</span>
            </button>
          ))}
        </div>
      )}

      {/* Disk Conflict Protection Banner (409 file_conflict) */}
      {diskConflict && mode === 'file' && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-2 border-b border-amber-500/40 bg-amber-500/12 px-3 py-1.5 text-xs text-amber-100"
        >
          <div className="flex items-center gap-2 min-w-0">
            <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-300" />
            <span className="truncate">{diskConflict.reason}</span>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            <Button size="sm" variant="outline" className="h-6 px-2 text-[10.5px]" onClick={handleReloadFromDisk}>
              <RefreshCw className="h-3 w-3" />
              <span>Reload from Disk</span>
            </Button>
            <Button
              size="sm"
              variant="destructive"
              className="h-6 px-2 text-[10.5px]"
              disabled={isSaving}
              onClick={handleOverwriteDisk}
            >
              <Save className="h-3 w-3" />
              <span>Overwrite Disk</span>
            </Button>
          </div>
        </div>
      )}

      {/* Quick Fix / Code Actions Bar (⌘.) */}
      {codeActionsOpen && mode === 'file' && (
        <div className="border-b border-violet-500/30 bg-panel/90 px-3 py-1.5 space-y-1">
          <div className="flex items-center justify-between text-[10.5px] text-muted-foreground">
            <span className="inline-flex items-center gap-1.5 font-semibold text-foreground">
              <Lightbulb className="h-3 w-3 text-amber-300" />
              <span>Quick Fixes ({codeActions.length})</span>
            </span>
            <button
              type="button"
              onClick={() => setCodeActionsOpen(false)}
              aria-label="Close code actions"
              className="rounded p-0.5 hover:bg-accent hover:text-foreground cursor-pointer"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
          {codeActions.length === 0 ? (
            <div className="text-[11px] text-muted-foreground">No applicable quick fixes at cursor.</div>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {codeActions.map((act, idx) => (
                <button
                  key={`${act.title}-${idx}`}
                  type="button"
                  onClick={() => void applyCodeAction(act)}
                  className="inline-flex items-center gap-1.5 rounded border border-violet-500/35 bg-violet-500/12 px-2 py-1 text-[11px] text-violet-100 hover:bg-violet-500/25 cursor-pointer"
                >
                  <span>{act.title}</span>
                  {act.is_preferred && <span className="text-[9.5px] text-violet-300">★</span>}
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Enhanced Worktree Search & Replace Drawer (⌘⇧F / ⌘⇧H) */}
      {searchOpen && (
        <div className="border-b border-border bg-panel/75 px-3 py-2 space-y-1.5">
          <div className="flex items-center gap-1.5">
            <HintTooltip label="Toggle Replace">
              <button
                type="button"
                aria-label="Toggle worktree replace"
                onClick={() => dispatch({ type: 'toggle_search', open: true, replace: !replaceOpen })}
                className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                {replaceOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
              </button>
            </HintTooltip>
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
              <input
                autoFocus
                value={searchQuery}
                onChange={(e) => void handleSearchWorktree(e.target.value)}
                placeholder="Search text across worktree files..."
                aria-label="Worktree search query"
                className="h-7 w-full rounded-md border border-input bg-background/80 pl-7 pr-2 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
            </div>

            <div className="inline-flex items-center gap-0.5 shrink-0">
              <HintTooltip label="Match Case">
                <button
                  type="button"
                  aria-label="Match case"
                  aria-pressed={Boolean(searchOptions.case_sensitive)}
                  onClick={() => toggleSearchOption('case_sensitive')}
                  className={cn(
                    'h-6 w-6 rounded border font-mono text-[10.5px] font-semibold cursor-pointer',
                    searchOptions.case_sensitive
                      ? 'border-violet-500/60 bg-violet-500/20 text-violet-100'
                      : 'border-border bg-background/70 text-muted-foreground hover:text-foreground',
                  )}
                >
                  Aa
                </button>
              </HintTooltip>
              <HintTooltip label="Match Whole Word">
                <button
                  type="button"
                  aria-label="Match whole word"
                  aria-pressed={Boolean(searchOptions.whole_word)}
                  onClick={() => toggleSearchOption('whole_word')}
                  className={cn(
                    'h-6 w-6 rounded border font-mono text-[10.5px] font-semibold underline cursor-pointer',
                    searchOptions.whole_word
                      ? 'border-violet-500/60 bg-violet-500/20 text-violet-100'
                      : 'border-border bg-background/70 text-muted-foreground hover:text-foreground',
                  )}
                >
                  ab
                </button>
              </HintTooltip>
              <HintTooltip label="Use Regular Expression">
                <button
                  type="button"
                  aria-label="Use regex"
                  aria-pressed={Boolean(searchOptions.regex)}
                  onClick={() => toggleSearchOption('regex')}
                  className={cn(
                    'h-6 w-6 rounded border font-mono text-[10.5px] font-semibold cursor-pointer',
                    searchOptions.regex
                      ? 'border-violet-500/60 bg-violet-500/20 text-violet-100'
                      : 'border-border bg-background/70 text-muted-foreground hover:text-foreground',
                  )}
                >
                  .*
                </button>
              </HintTooltip>
              <HintTooltip label="Files to include / exclude">
                <button
                  type="button"
                  aria-label="Toggle file filters"
                  aria-pressed={showFilters}
                  onClick={() => setShowFilters((v) => !v)}
                  className={cn(
                    'h-6 rounded border px-1.5 font-mono text-[10px] cursor-pointer',
                    showFilters || searchOptions.include_glob || searchOptions.exclude_glob
                      ? 'border-violet-500/60 bg-violet-500/20 text-violet-100'
                      : 'border-border bg-background/70 text-muted-foreground hover:text-foreground',
                  )}
                >
                  Files
                </button>
              </HintTooltip>
            </div>

            <span className="font-mono text-[10.5px] text-muted-foreground shrink-0">
              {searching ? 'Searching...' : `${searchMatches.length}${searchTruncated ? '+' : ''} hits`}
            </span>
            <button
              type="button"
              onClick={() => dispatch({ type: 'toggle_search', open: false })}
              aria-label="Close worktree search"
              className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>

          {replaceOpen && (
            <div className="flex items-center gap-1.5 pl-6">
              <div className="relative flex-1">
                <Replace className="pointer-events-none absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                <input
                  value={replaceQuery}
                  onChange={(e) => dispatch({ type: 'set_replace_query', query: e.target.value })}
                  placeholder="Replace with..."
                  aria-label="Worktree replace text"
                  className="h-7 w-full rounded-md border border-input bg-background/80 pl-7 pr-2 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
                />
              </div>
              <Button
                size="sm"
                variant="secondary"
                disabled={!searchQuery.trim() || searchMatches.length === 0 || replacing}
                onClick={() => void handleReplaceInFiles()}
                className="h-7 px-2.5 text-[11px]"
              >
                {replacing ? <Loader2 className="h-3 w-3 animate-spin" /> : <Replace className="h-3 w-3" />}
                <span>Replace All</span>
              </Button>
            </div>
          )}

          {showFilters && (
            <div className="grid grid-cols-2 gap-2 pl-6">
              <input
                value={searchOptions.include_glob ?? ''}
                onChange={(e) => {
                  const next = { ...searchOptions, include_glob: e.target.value };
                  dispatch({ type: 'set_search_options', patch: { include_glob: e.target.value } });
                  if (searchQuery.trim()) void handleSearchWorktree(searchQuery, next);
                }}
                placeholder="Include globs (e.g. *.ts, src/**)"
                aria-label="Include file globs"
                className="h-6 rounded border border-input bg-background/80 px-2 font-mono text-[10.5px] text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
              <input
                value={searchOptions.exclude_glob ?? ''}
                onChange={(e) => {
                  const next = { ...searchOptions, exclude_glob: e.target.value };
                  dispatch({ type: 'set_search_options', patch: { exclude_glob: e.target.value } });
                  if (searchQuery.trim()) void handleSearchWorktree(searchQuery, next);
                }}
                placeholder="Exclude globs (e.g. *_test.go, dist/**)"
                aria-label="Exclude file globs"
                className="h-6 rounded border border-input bg-background/80 px-2 font-mono text-[10.5px] text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
              />
            </div>
          )}

          {searchMatches.length > 0 && (
            <div className="max-h-40 overflow-y-auto rounded-md border border-border/70 bg-background/80 divide-y divide-border/50">
              {searchMatches.map((m, idx) => (
                <button
                  key={`${m.path}:${m.line}:${idx}`}
                  type="button"
                  onClick={() => {
                    onChangeMode?.('file');
                    handleJumpToMatch(m);
                  }}
                  className="flex w-full items-center gap-2 px-2.5 py-1 text-left font-mono text-[11px] hover:bg-accent/60 cursor-pointer"
                >
                  <span className="text-sky-300 shrink-0 max-w-[200px] truncate">{m.path}</span>
                  <span className="text-muted-foreground shrink-0">:{m.line}</span>
                  <span className="truncate text-foreground/85">{m.preview}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Viewer / CodeMirror 6 Body */}
      <div className="min-h-0 flex-1 overflow-auto font-mono text-[11.5px] leading-[1.6]">
        {loading ? (
          <div className="p-6 text-xs text-muted-foreground font-sans">Loading workspace content...</div>
        ) : mode === 'diff' ? (
          !diff ? (
            <div className="p-8 text-center font-sans text-xs text-muted-foreground">
              Select a modified file in the <span className="text-foreground">Changes</span> inspector to inspect its live diff.
            </div>
          ) : diff.binary ? (
            <div className="p-6 font-sans text-xs text-muted-foreground">Binary file diff cannot be rendered as text.</div>
          ) : diff.hunks.length === 0 ? (
            <div className="p-6 font-sans text-xs text-muted-foreground">No working-tree diff hunks for {diff.path}.</div>
          ) : diffLayout === 'inline' ? (
            <div className={wordWrap ? 'w-full' : 'min-w-max'}>
              {diff.hunks.map((hunk, hi) => (
                <div key={hi}>
                  <div className="bg-sky-500/10 border-y border-border/60 px-3 py-0.5 text-[11px] text-sky-300/90">
                    {hunk.header}
                  </div>
                  {hunk.lines.map((line, li) => (
                    <div
                      key={li}
                      className={cn(
                        'flex',
                        line.kind === 'add' && 'bg-emerald-500/12 text-emerald-200',
                        line.kind === 'delete' && 'bg-rose-500/12 text-rose-200',
                        line.kind === 'context' && 'text-foreground/80',
                      )}
                    >
                      <span className="w-12 shrink-0 select-none whitespace-nowrap tabular-nums border-r border-border/40 px-2 text-right text-[10.5px] text-muted-foreground/50">
                        {line.old_line || ''}
                      </span>
                      {line.new_line ? (
                        <button
                          type="button"
                          title={`Open ${diff.path} at line ${line.new_line}`}
                          onClick={() => handleOpenDiffLineInSource(line.new_line)}
                          className="w-12 shrink-0 select-none whitespace-nowrap tabular-nums border-r border-border/40 px-2 text-right text-[10.5px] text-muted-foreground/65 hover:bg-violet-500/20 hover:text-violet-200 cursor-pointer"
                        >
                          {line.new_line}
                        </button>
                      ) : (
                        <span className="w-12 shrink-0 select-none whitespace-nowrap tabular-nums border-r border-border/40 px-2 text-right text-[10.5px] text-muted-foreground/50" />
                      )}
                      <span className="w-5 shrink-0 select-none whitespace-nowrap text-center opacity-75">
                        {line.kind === 'add' ? '+' : line.kind === 'delete' ? '-' : ' '}
                      </span>
                      <span
                        className={cn(
                          'min-w-0 flex-1 pr-4',
                          wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre',
                        )}
                        dangerouslySetInnerHTML={{ __html: highlightSingleLine(line.content, diff.language) }}
                      />
                    </div>
                  ))}
                </div>
              ))}
            </div>
          ) : (
            <SplitDiffTable
              hunks={diff.hunks}
              language={diff.language}
              wordWrap={wordWrap}
              onClickNewLine={handleOpenDiffLineInSource}
            />
          )
        ) : !file || (activeFilePath === undefined && openFileTabs.length === 0 && !file) ? (
          <div className="p-8 text-center font-sans text-xs text-muted-foreground">
            Click any file in the <span className="text-foreground">Files</span> inspector or press{' '}
            <kbd className="rounded border border-border px-1 py-0.5 font-mono text-[10px]">⌘P</kbd> to quick-open a file.
          </div>
        ) : viewer ? (
          <div className="h-full font-sans">
            {viewer.render({
              fallback: file.preview === 'text' && (
                <Button size="sm" variant="outline" onClick={() => showView(file.path, TEXT_VIEW)}>
                  {t(locale, 'plugins.file.showAsText')}
                </Button>
              ),
            })}
          </div>
        ) : file.preview !== 'text' ? (
          <div className="p-6 font-sans text-xs text-muted-foreground">
            Preview unavailable ({file.preview}): {file.reason}
          </div>
        ) : (
          <CodeMirrorEditor
            locale={locale}
            tabCacheScope={tabCacheScope}
            filePath={state.filePath || file.path}
            language={file.language}
            value={state.draft}
            wordWrap={wordWrap}
            fontSize={fontSize}
            indentMeta={indentMeta}
            diagnostics={diagnostics}
            jumpTarget={state.jumpTarget}
            onChange={(next) => dispatch({ type: 'set_draft', content: next })}
            onSave={handleSave}
            onCursorChange={setCursorStats}
            onChangeFontSize={setFontSize}
            onFormat={() => void handleFormat()}
            onCodeActions={(range) => void handleCodeActions(range)}
            onReferences={(line, char, content) => void handleReferences(line, char, content)}
            onRenameRequest={(line, character, initialName) =>
              setRenameModal({ line, character, initialName })
            }
            onOpenGoToLine={() => setGoToLineOpen(true)}
            onOpenSymbols={() => {
              setSymbolsOpen(true);
              void refreshSymbols();
            }}
            onNavigateBack={navigateBack}
            onNavigateForward={navigateForward}
            onComplete={handleComplete}
            onDefinition={handleDefinition}
            onOpenLocation={handleOpenLocation}
            onHover={handleHover}
            onSignatureHelp={handleSignatureHelp}
          />
        )}
      </div>

      {mode === 'file' && file?.preview === 'text' && !viewer && state.missingServer && (
        <MissingServerNotice locale={locale} server={state.missingServer} />
      )}

      {/* Collapsible LSP References Drawer (⇧F12) */}
      {mode === 'file' && referencesOpen && (
        <div className="max-h-40 shrink-0 overflow-y-auto border-t border-border bg-panel/85 px-3 py-1.5 space-y-1">
          <div className="flex items-center justify-between text-[10.5px] text-muted-foreground">
            <span className="font-semibold text-foreground">
              References ({loadingReferences ? '…' : references.length})
            </span>
            <button
              type="button"
              onClick={() => setReferencesOpen(false)}
              aria-label="Close references drawer"
              className="rounded p-0.5 hover:bg-accent hover:text-foreground cursor-pointer"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
          {loadingReferences ? (
            <div className="py-1 text-[11px] text-muted-foreground">Searching workspace references…</div>
          ) : references.length === 0 ? (
            <div className="py-1 text-[11px] text-muted-foreground">No references found.</div>
          ) : (
            references.map((loc, idx) => (
              <button
                key={`${loc.path || loc.uri}:${loc.range?.start?.line ?? 0}:${idx}`}
                type="button"
                onClick={() => handleOpenLocation(loc, cursorStats.line, cursorStats.col)}
                className="flex w-full items-center gap-2 rounded px-1.5 py-1 text-left font-mono text-[11px] hover:bg-accent/60 cursor-pointer"
              >
                <span className="truncate text-sky-300">{loc.path || loc.uri}</span>
                <span className="shrink-0 text-muted-foreground">
                  L{(loc.range?.start?.line ?? 0) + 1}:{(loc.range?.start?.character ?? 0) + 1}
                </span>
              </button>
            ))
          )}
        </div>
      )}

      {/* Collapsible LSP Diagnostics Drawer */}
      {mode === 'file' && diagnosticsOpen && (
        <div className="max-h-36 shrink-0 overflow-y-auto border-t border-border bg-panel/80 px-3 py-1.5 space-y-1">
          <div className="flex items-center justify-between text-[10.5px] text-muted-foreground">
            <span className="font-semibold text-foreground">
              Diagnostics ({diagnostics.length}) · {lspServerName || 'LSP'}
            </span>
            <span className="font-mono text-[10px]">F12 def · ⇧F12 refs · F2 rename · ⌘. quick fix</span>
          </div>
          {diagnostics.length === 0 ? (
            <div className="text-[11px] text-emerald-300/90 py-1">No errors or warnings in {file?.path}.</div>
          ) : (
            diagnostics.map((d, idx) => (
              <button
                key={idx}
                type="button"
                onClick={() =>
                  dispatch({
                    type: 'jump_to',
                    line: (d.range?.start?.line ?? 0) + 1,
                    col: (d.range?.start?.character ?? 0) + 1,
                  })
                }
                className="flex w-full items-start gap-2 rounded px-1.5 py-1 text-left text-[11px] hover:bg-accent/60 cursor-pointer"
              >
                {d.severity === 1 ? (
                  <AlertCircle className="h-3.5 w-3.5 shrink-0 text-rose-400 mt-0.5" />
                ) : (
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-400 mt-0.5" />
                )}
                <span className="font-mono text-[10.5px] text-muted-foreground shrink-0">
                  L{(d.range?.start?.line ?? 0) + 1}:{(d.range?.start?.character ?? 0) + 1}
                </span>
                <span className="text-foreground/90">{d.message}</span>
              </button>
            ))
          )}
        </div>
      )}

      {/* VS Code-style Bottom Editor Status Bar */}
      {isTextEditorVisible && (
        <EditorStatusBar
          cursor={cursorStats}
          indentMeta={indentMeta}
          languageLabel={pluginLanguage ?? file?.language}
          fontSize={fontSize}
          formatOnSave={formatOnSave}
          lspAvailable={lspAvailable}
          lspServerName={lspServerName}
          errorCount={errorCount}
          warnCount={warnCount}
          onOpenGoToLine={() => setGoToLineOpen(true)}
          onCycleIndent={cycleIndent}
          onChangeFontSize={setFontSize}
          onToggleFormatOnSave={toggleFormatOnSave}
          onToggleDiagnostics={() => dispatch({ type: 'toggle_diagnostics' })}
        />
      )}
    </div>
  );
}

function SplitDiffTable({
  hunks,
  language,
  wordWrap,
  onClickNewLine,
}: {
  hunks: FileDiffDTO['hunks'];
  language?: string;
  wordWrap: boolean;
  onClickNewLine?: (lineNo?: number) => void;
}) {
  return (
    <div className={wordWrap ? 'w-full' : 'min-w-max'}>
      {hunks.map((hunk, hi) => {
        const rows: Array<{ left?: DiffLineDTO; right?: DiffLineDTO }> = [];
        for (const line of hunk.lines) {
          if (line.kind === 'context') {
            rows.push({ left: line, right: line });
          } else if (line.kind === 'delete') {
            rows.push({ left: line });
          } else if (line.kind === 'add') {
            const last = rows[rows.length - 1];
            if (last && last.left?.kind === 'delete' && !last.right) {
              last.right = line;
            } else {
              rows.push({ right: line });
            }
          }
        }
        return (
          <div key={hi}>
            <div className="bg-sky-500/10 border-y border-border/60 px-3 py-0.5 text-[11px] text-sky-300/90">
              {hunk.header}
            </div>
            {rows.map((row, ri) => (
              <div
                key={ri}
                className="grid grid-cols-2 divide-x divide-border/50"
              >
                <div
                  className={cn(
                    'flex min-w-0',
                    row.left?.kind === 'delete' && 'bg-rose-500/12 text-rose-200',
                    row.left?.kind === 'context' && 'text-foreground/80',
                  )}
                >
                  <span className="w-11 shrink-0 select-none whitespace-nowrap tabular-nums px-1.5 text-right text-[10px] text-muted-foreground/50">
                    {row.left?.old_line || ''}
                  </span>
                  <span
                    className={cn(
                      'px-2 min-w-0 flex-1',
                      wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre truncate',
                    )}
                    dangerouslySetInnerHTML={{
                      __html: row.left ? highlightSingleLine(row.left.content, language) : '',
                    }}
                  />
                </div>
                <div
                  className={cn(
                    'flex min-w-0',
                    row.right?.kind === 'add' && 'bg-emerald-500/12 text-emerald-200',
                    row.right?.kind === 'context' && 'text-foreground/80',
                  )}
                >
                  {row.right?.new_line ? (
                    <button
                      type="button"
                      title={`Open line ${row.right.new_line} in Source`}
                      onClick={() => onClickNewLine?.(row.right?.new_line)}
                      className="w-11 shrink-0 select-none whitespace-nowrap tabular-nums px-1.5 text-right text-[10px] text-muted-foreground/65 hover:bg-violet-500/20 hover:text-violet-200 cursor-pointer"
                    >
                      {row.right.new_line}
                    </button>
                  ) : (
                    <span className="w-11 shrink-0 select-none whitespace-nowrap tabular-nums px-1.5 text-right text-[10px] text-muted-foreground/50" />
                  )}
                  <span
                    className={cn(
                      'px-2 min-w-0 flex-1',
                      wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre truncate',
                    )}
                    dangerouslySetInnerHTML={{
                      __html: row.right ? highlightSingleLine(row.right.content, language) : '',
                    }}
                  />
                </div>
              </div>
            ))}
          </div>
        );
      })}
    </div>
  );
}
