import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  BookOpen,
  Brain,
  CheckCircle2,
  Circle,
  Copy,
  File,
  FileDiff,
  FilePlus,
  Folder,
  FolderOpen,
  FolderPlus,
  GitCommitHorizontal,
  GitPullRequest,
  ListTodo,
  Loader2,
  Maximize2,
  Minus,
  Pencil,
  Pin,
  Plus,
  RefreshCw,
  RotateCcw,
  StickyNote,
  Trash2,
  Upload,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { Input, Textarea } from '@/shared/ui/input';
import { pushErrorToast, pushToast } from '@/shared/ui/toast';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { Tree, type TreeItem } from '@/shared/ui/tree';
import { useInspectorState } from '@/features/inspector';
import { createEditorCommands } from '@/features/editor';
import { usePRMonitor } from '../hooks/usePRMonitor';
import { PRMonitorPanel } from './PRMonitorPanel';
import { WatchersCard } from './WatchersCard';
import { MarkdownPreview } from '@/features/notes';
import { isPluginTab, PluginIcon, PluginPanelSlot, type PluginTab } from '@/features/plugins';
import type { DaemonTransport } from '@/shared/api/http';
import { getUnsavedFiles } from '@/shared/lib/unsavedFiles';
import { movedPath } from '@/shared/lib/movedPath';
import { useActionFeedback } from '@/shared/lib/useActionFeedback';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import type {
  ChangesSummaryDTO,
  CrossLinkDTO,
  EffectiveBotProfile,
  FileTreeResponse,
  HandoverDTO,
  InspectorTab,
  Locale,
  NoteDTO,
  ProjectMemoryItemDTO,
  PullRequestDTO,
  TodoDTO,
  TreeEntryDTO,
  VerificationRunDTO,
} from '@/shared/api/types';

export interface InspectorPanelProps {
  activeTab: InspectorTab;
  onSelectTab: (tab: InspectorTab) => void;
  /** Panels of plugins, after the built-in tabs. */
  pluginTabs?: PluginTab[];
  fileTree: FileTreeResponse | null;
  selectedFilePath?: string;
  onSelectFile: (path: string) => void;
  changes: ChangesSummaryDTO | null;
  selectedDiffPath?: string;
  onSelectDiffFile: (path: string) => void;
  onRefreshFiles?: () => unknown;
  /** A file or a folder has another path now. */
  onPathRenamed?: (from: string, to: string) => void;
  todos: TodoDTO[];
  handovers: HandoverDTO[];
  memoryRecords: ProjectMemoryItemDTO[];
  onCreateTodo?: (title: string) => void;
  onToggleTodo?: (todo: TodoDTO) => void;
  onDeleteTodo?: (todoId: string) => void;
  notes: NoteDTO[];
  onCreateNote?: (title: string, content: string) => void | Promise<unknown>;
  onUpdateNote?: (note: NoteDTO, title: string, content: string) => void | Promise<unknown>;
  onOpenNotesEditor?: (noteId?: string) => void;
  onOpenMemoryInspector?: () => void;
  pullRequests: PullRequestDTO[];
  verifications: VerificationRunDTO[];
  crossLinks: CrossLinkDTO[];
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  worktreeId?: string;
  bots?: EffectiveBotProfile[];
  onForwardPRToChat?: (prompt: string) => void;
  onOpenCredentialsSettings?: () => void;
  locale: Locale;
}

const INSPECTOR_TABS: Array<{ id: InspectorTab; labelKey: string; icon: typeof Folder }> = [
  { id: 'files', labelKey: 'inspector.files', icon: Folder },
  { id: 'changes', labelKey: 'inspector.changes', icon: FileDiff },
  { id: 'todo', labelKey: 'inspector.todo', icon: ListTodo },
  { id: 'notes', labelKey: 'inspector.notes', icon: StickyNote },
  { id: 'pr', labelKey: 'inspector.pr', icon: GitPullRequest },
];

export function InspectorPanel({
  activeTab,
  onSelectTab,
  pluginTabs = [],
  fileTree,
  selectedFilePath,
  onSelectFile,
  changes,
  selectedDiffPath,
  onSelectDiffFile,
  onRefreshFiles,
  onPathRenamed,
  todos,
  handovers,
  memoryRecords,
  onCreateTodo,
  onToggleTodo,
  onDeleteTodo,
  notes,
  onCreateNote,
  onUpdateNote,
  onOpenNotesEditor,
  onOpenMemoryInspector,
  pullRequests,
  verifications,
  crossLinks,
  transport,
  projectId,
  threadId,
  worktreeId,
  bots,
  onForwardPRToChat,
  onOpenCredentialsSettings,
  locale,
}: InspectorPanelProps) {
  const [draft, dispatch] = useInspectorState();
  const tabs = [
    ...INSPECTOR_TABS.map(({ id, labelKey, icon: Icon }) => ({
      id,
      label: t(locale, labelKey),
      icon: <Icon className="h-3.5 w-3.5" />,
    })),
    ...pluginTabs.map(({ id, panel }) => ({
      id,
      label: panel.title,
      icon: <PluginIcon name={panel.icon} />,
    })),
  ];
  const noteFeedback = useActionFeedback();
  const prMonitor = usePRMonitor(transport, projectId, threadId, worktreeId, activeTab === 'pr');
  const { newTodoTitle, editingNoteId, noteTitle, noteContent, creatingNote } = draft;

  const changeCount = changes?.changes.length ?? 0;
  const stagedCount = changes?.changes.filter((c) => c.staged).length ?? 0;
  const scopePrefix = `${projectId ?? ''}:${worktreeId ?? ''}`;
  const [loadedDirs, setLoadedDirs] = useState<Record<string, TreeEntryDTO[]>>({});
  const [openDirs, setOpenDirs] = useState<ReadonlySet<string>>(new Set());
  const [renamingPath, setRenamingPath] = useState<string>();
  const [commitMessage, setCommitMessage] = useState('');
  const [gitBusy, setGitBusy] = useState(false);

  type FileModalState =
    | { kind: 'create'; isDir: boolean; baseDir: string }
    | { kind: 'delete'; path: string; isDir: boolean }
    | { kind: 'discard'; paths?: string[]; all?: boolean };
  const [fileModal, setFileModal] = useState<FileModalState | null>(null);
  const [fileModalInput, setFileModalInput] = useState('');
  const [fileModalBusy, setFileModalBusy] = useState(false);

  const editorCommands = useMemo(
    () => (transport ? createEditorCommands(transport) : null),
    [transport],
  );

  const openCreateModal = useCallback((isDir: boolean, baseDir = '') => {
    setFileModal({ kind: 'create', isDir, baseDir });
    setFileModalInput(baseDir ? `${baseDir}/` : '');
  }, []);

  const copyRelativePath = useCallback((relPath: string) => {
    if (navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(relPath).then(() => {
        pushToast({ title: `Copied ${relPath}`, variant: 'success', durationMs: 2000 });
      });
    }
  }, []);

  const fetchDirectory = useCallback(
    async (relPath: string): Promise<TreeEntryDTO[]> => {
      if (!transport || !projectId) return [];
      const params = new URLSearchParams({ path: relPath, depth: '2' });
      if (worktreeId) params.set('worktree_id', worktreeId);
      const res = await transport.request<FileTreeResponse>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files?${params.toString()}`,
      );
      return res.entries ?? [];
    },
    [transport, projectId, worktreeId],
  );

  const loadDirectory = useCallback(
    async (relPath: string) => {
      const entries = await fetchDirectory(relPath);
      setLoadedDirs((prev) => ({ ...prev, [relPath]: entries }));
    },
    [fetchDirectory],
  );

  /** Reads the opened folders again, so they do not turn empty. The ones that are gone are left out. */
  const reloadDirs = useCallback(
    async (whereIs: (path: string) => string = (path) => path) => {
      const paths = Object.keys(loadedDirs).map(whereIs);
      const answers = await Promise.allSettled(paths.map(fetchDirectory));
      setLoadedDirs(
        Object.fromEntries(
          answers.flatMap((answer, i) => (answer.status === 'fulfilled' ? [[paths[i], answer.value]] : [])),
        ),
      );
    },
    [fetchDirectory, loadedDirs],
  );

  /** A name with a slash moves: from the same folder, or from the top when it starts with one. */
  const renameEntry = useCallback(
    async ({ id: from }: TreeItem, name: string) => {
      if (!editorCommands || !projectId) return undefined;
      const unsaved = getUnsavedFiles().filter((path) => movedPath(path, from, '') !== path);
      if (unsaved.length > 0) {
        pushErrorToast(`Save ${unsaved.join(', ')} first.`, 'Nothing was renamed');
        return undefined;
      }
      const target = name.startsWith('/') ? name.replace(/^\/+/, '') : from.slice(0, from.lastIndexOf('/') + 1) + name;
      try {
        const { path: to } = await editorCommands.renameEntry(projectId, {
          worktree_id: worktreeId,
          old_path: from,
          new_path: target,
        });
        const whereIs = (path: string) => movedPath(path, from, to);
        onPathRenamed?.(from, to);
        setOpenDirs((prev) => new Set([...prev].map(whereIs)));
        await Promise.allSettled([reloadDirs(whereIs), onRefreshFiles?.()]);
        return to;
      } catch (err) {
        pushErrorToast(err, 'Nothing was renamed');
        return undefined;
      }
    },
    [editorCommands, onPathRenamed, onRefreshFiles, projectId, reloadDirs, worktreeId],
  );

  const runFileModalSubmit = useCallback(async () => {
    if (!fileModal || !editorCommands || !projectId || fileModalBusy) return;
    setFileModalBusy(true);
    try {
      if (fileModal.kind === 'create') {
        const clean = fileModalInput.trim().replace(/^\/+/, '');
        if (!clean) return;
        const created = await editorCommands.createEntry(projectId, {
          worktree_id: worktreeId,
          path: clean,
          is_dir: fileModal.isDir,
          content: '',
        });
        void reloadDirs();
        onRefreshFiles?.();
        pushToast({
          title: `Created ${fileModal.isDir ? 'folder' : 'file'} ${created.path}`,
          variant: 'success',
          durationMs: 2500,
        });
        if (!fileModal.isDir) {
          onSelectFile(created.path);
        }
        setFileModal(null);
      } else if (fileModal.kind === 'delete') {
        await editorCommands.deleteEntry(projectId, fileModal.path, worktreeId);
        void reloadDirs();
        onRefreshFiles?.();
        pushToast({ title: `Deleted ${fileModal.path}`, variant: 'success', durationMs: 2500 });
        setFileModal(null);
      } else if (fileModal.kind === 'discard') {
        await editorCommands.gitDiscard(projectId, {
          worktree_id: worktreeId,
          paths: fileModal.paths,
          all: fileModal.all,
        });
        onRefreshFiles?.();
        pushToast({
          title: fileModal.all ? 'Discarded all uncommitted changes' : `Discarded ${fileModal.paths?.[0] ?? 'changes'}`,
          variant: 'success',
          durationMs: 2500,
        });
        setFileModal(null);
      }
    } catch (err) {
      pushErrorToast(
        err,
        fileModal.kind === 'discard' ? 'Git discard failed' : 'File operation failed',
      );
    } finally {
      setFileModalBusy(false);
    }
  }, [editorCommands, fileModal, fileModalBusy, fileModalInput, onRefreshFiles, onSelectFile, projectId, reloadDirs, worktreeId]);

  const fileItems = useMemo(
    () =>
      fileTreeItems(
        fileTree?.entries ?? [],
        loadedDirs,
        transport && projectId
          ? {
              onNewFileIn: (dir) => openCreateModal(false, dir),
              onCopyPath: copyRelativePath,
              onRename: setRenamingPath,
              onDelete: (p, isDir) => setFileModal({ kind: 'delete', path: p, isDir }),
            }
          : undefined,
      ),
    [copyRelativePath, fileTree, loadedDirs, openCreateModal, projectId, transport],
  );

  const runGitAction = useCallback(
    async (
      endpoint: 'stage' | 'unstage' | 'commit' | 'push',
      body: Record<string, unknown>,
      successTitle: string,
    ) => {
      if (!transport || !projectId || gitBusy) return;
      setGitBusy(true);
      try {
        await transport.request(
          'POST',
          `/api/v1/projects/${encodeURIComponent(projectId)}/git/${endpoint}`,
          { worktree_id: worktreeId, ...body },
        );
        if (endpoint === 'commit') {
          setCommitMessage('');
        }
        pushToast({ title: successTitle, variant: 'success', durationMs: 3000 });
        onRefreshFiles?.();
      } catch (err) {
        pushErrorToast(err, `Git ${endpoint} failed`);
      } finally {
        setGitBusy(false);
      }
    },
    [transport, projectId, worktreeId, gitBusy, onRefreshFiles],
  );

  useEffect(() => {
    setLoadedDirs({});
    setOpenDirs(new Set());
    setRenamingPath(undefined);
  }, [scopePrefix]);

  const setDirOpen = useCallback((relPath: string, nextOpen: boolean) => {
    setOpenDirs((prev) => {
      const next = new Set(prev);
      if (nextOpen) next.add(relPath);
      else next.delete(relPath);
      return next;
    });
  }, []);

  return (
    <aside
      aria-label="Right Inspector"
      className="flex h-full w-[308px] shrink-0 flex-col border-l border-border bg-panel select-none"
    >
      {/* Top Icon Strip */}
      <div className="flex items-center justify-between border-b border-border px-2 py-1.5 bg-rail/50">
        <div className="flex min-w-0 items-center gap-0.5 overflow-x-auto [scrollbar-width:none]">
          {tabs.map(({ id, label, icon }) => {
            const active = activeTab === id;
            return (
              <Tooltip key={id}>
                <TooltipTrigger asChild>
                  <button
                    type="button"
                    onClick={() => onSelectTab(id)}
                    aria-label={label}
                    className={cn(
                      'relative flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-[11px] font-medium transition-colors cursor-pointer',
                      active
                        ? 'bg-accent text-foreground shadow-xs'
                        : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                    )}
                  >
                    {icon}
                    {id === 'changes' && changeCount > 0 && (
                      <span className="rounded-full bg-amber-500/20 px-1 text-[9.5px] font-mono text-amber-300">
                        {changeCount}
                      </span>
                    )}
                  </button>
                </TooltipTrigger>
                <TooltipContent side="bottom">{label}</TooltipContent>
              </Tooltip>
            );
          })}
        </div>

        {(activeTab === 'files' || activeTab === 'changes') && onRefreshFiles && (
          <Button size="icon-sm" variant="ghost" onClick={onRefreshFiles} aria-label="Refresh worktree">
            <RefreshCw className="h-3 w-3" />
          </Button>
        )}
      </div>

      {/* Active Section Title */}
      <div className="flex items-center justify-between border-b border-border/60 px-3 py-1.5 text-[11px] font-semibold text-foreground/90">
        <span className="truncate">{tabs.find((item) => item.id === activeTab)?.label ?? t(locale, 'inspector.files')}</span>
        {activeTab === 'files' && transport && projectId && (
          <div className="flex items-center gap-0.5">
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label="New file"
                  onClick={() => openCreateModal(false)}
                >
                  <FilePlus className="h-3.5 w-3.5" />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="bottom">New file</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label="New folder"
                  onClick={() => openCreateModal(true)}
                >
                  <FolderPlus className="h-3.5 w-3.5" />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="bottom">New folder</TooltipContent>
            </Tooltip>
          </div>
        )}
        {activeTab === 'changes' && changes && (
          <span className="font-mono text-[10px] space-x-1.5">
            <span className="text-emerald-400">+{changes.total_additions}</span>
            <span className="text-rose-400">-{changes.total_deletions}</span>
          </span>
        )}
        {activeTab === 'notes' && (
          <div className="flex items-center gap-1">
            {onOpenNotesEditor && (
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label="Open full Notes editor"
                    onClick={() => onOpenNotesEditor()}
                  >
                    <Maximize2 className="h-3 w-3" />
                  </Button>
                </TooltipTrigger>
                <TooltipContent side="bottom">Open full Markdown Notes editor</TooltipContent>
              </Tooltip>
            )}
            {onCreateNote && (
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="New note"
                onClick={() => dispatch({ type: 'start_create_note' })}
              >
                <Plus className="h-3.5 w-3.5" />
              </Button>
            )}
          </div>
        )}
      </div>

      {/* Tab Body */}
      <div className={cn('flex-1', isPluginTab(activeTab) ? 'min-h-0' : 'overflow-y-auto px-2 py-2')}>
        {isPluginTab(activeTab) && <PluginPanelSlot tabId={activeTab} />}

        {activeTab === 'files' && (
          <div className="space-y-0.5">
            {fileTree?.truncated && (
              <div className="mb-1 rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-1 text-[10.5px] text-amber-200">
                Showing first {fileTree.entries.length} entries (tree truncated). Expand folders to load deeper files.
              </div>
            )}
            {!fileTree || fileTree.entries.length === 0 ? (
              <div className="px-2 py-4 text-center text-xs text-muted-foreground">No files loaded</div>
            ) : (
              <Tree
                key={scopePrefix}
                aria-label="Project files"
                className="font-mono"
                items={fileItems}
                expandedIds={openDirs}
                onExpandedChange={setDirOpen}
                selectedId={selectedFilePath}
                onSelect={(item) => onSelectFile(item.id)}
                onLoadChildren={transport && projectId ? (item) => loadDirectory(item.id) : undefined}
                onRename={transport && projectId ? renameEntry : undefined}
                renamingId={renamingPath}
                onRenamingChange={setRenamingPath}
              />
            )}
          </div>
        )}

        {activeTab === 'changes' && (
          <div className="space-y-1.5">
            {changes?.branch && (
              <div className="flex items-center justify-between gap-2 rounded-md border border-border/60 bg-panel/60 px-2 py-1 font-mono text-[10.5px] text-muted-foreground">
                <span className="truncate text-foreground/85">{changes.branch}</span>
                {changes.is_git_repo && (
                  <span className="shrink-0 text-[10px]">
                    {stagedCount > 0 ? `${stagedCount} staged · ` : ''}
                    {changes.changes.length} {changes.changes.length === 1 ? 'change' : 'changes'}
                  </span>
                )}
              </div>
            )}

            {transport && projectId && changes?.is_git_repo && (
              <div className="space-y-1.5 rounded-md border border-border/60 bg-card/50 p-2">
                <Input
                  value={commitMessage}
                  onChange={(e) => setCommitMessage(e.target.value)}
                  placeholder="Commit message…"
                  aria-label="Commit message"
                  className="h-7 text-[11px] bg-background/80"
                  disabled={gitBusy}
                  onKeyDown={(e) => {
                    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && commitMessage.trim() && stagedCount > 0) {
                      e.preventDefault();
                      void runGitAction('commit', { message: commitMessage.trim() }, 'Changes committed');
                    }
                  }}
                />
                <div className="flex items-center gap-1">
                  <Button
                    type="button"
                    size="sm"
                    disabled={gitBusy || stagedCount === 0 || !commitMessage.trim()}
                    className="h-6 flex-1 text-[10.5px]"
                    onClick={() =>
                      void runGitAction('commit', { message: commitMessage.trim() }, 'Changes committed')
                    }
                  >
                    <GitCommitHorizontal className="h-3 w-3" />
                    <span>Commit ({stagedCount})</span>
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={gitBusy}
                    className="h-6 px-2 text-[10.5px]"
                    title="Push current branch to origin"
                    onClick={() => void runGitAction('push', { set_upstream: true }, 'Branch pushed')}
                  >
                    <Upload className="h-3 w-3" />
                    <span>Push</span>
                  </Button>
                </div>
                {changes.changes.length > 0 && (
                  <div className="flex items-center justify-between pt-0.5 text-[10px] text-muted-foreground">
                    <button
                      type="button"
                      disabled={gitBusy}
                      onClick={() => void runGitAction('stage', { all: true }, 'Staged all changes')}
                      className="hover:text-foreground cursor-pointer disabled:opacity-40"
                    >
                      + Stage all
                    </button>
                    {stagedCount > 0 && (
                      <button
                        type="button"
                        disabled={gitBusy}
                        onClick={() => void runGitAction('unstage', { all: true }, 'Unstaged all changes')}
                        className="hover:text-foreground cursor-pointer disabled:opacity-40"
                      >
                        − Unstage all
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={gitBusy}
                      onClick={() => setFileModal({ kind: 'discard', all: true })}
                      className="text-rose-300/80 hover:text-rose-200 cursor-pointer disabled:opacity-40"
                    >
                      ↺ Discard all
                    </button>
                  </div>
                )}
              </div>
            )}

            {!changes ? (
              <div className="px-2 py-6 text-center text-xs text-muted-foreground">
                Git status unavailable
              </div>
            ) : !changes.is_git_repo ? (
              <div className="px-2 py-6 text-center text-xs text-muted-foreground">
                Not a Git repository
              </div>
            ) : changes.changes.length === 0 ? (
              <div className="px-2 py-6 text-center text-xs text-muted-foreground">
                Working tree is clean
              </div>
            ) : (
              changes.changes.map((chg) => {
                const selected = selectedDiffPath === chg.path;
                const statusColor =
                  chg.status === 'A' || chg.status === '?'
                    ? 'text-emerald-400 bg-emerald-500/12 border-emerald-500/30'
                    : chg.status === 'D'
                      ? 'text-rose-400 bg-rose-500/12 border-rose-500/30'
                      : 'text-amber-300 bg-amber-500/12 border-amber-500/30';
                return (
                  <div
                    key={chg.path}
                    className={cn(
                      'group flex items-center gap-1 rounded-md px-2 py-1.5 transition-colors',
                      selected ? 'bg-accent text-foreground ring-1 ring-primary/35' : 'hover:bg-accent/50 text-foreground/85',
                    )}
                  >
                    <button
                      type="button"
                      onClick={() => onSelectDiffFile(chg.path)}
                      className="flex min-w-0 flex-1 items-center gap-2 text-left cursor-pointer"
                    >
                      <span
                        className={cn(
                          'flex h-4 w-4 shrink-0 items-center justify-center rounded border font-mono text-[10px] font-semibold',
                          statusColor,
                        )}
                      >
                        {chg.status}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1">
                          <span className="truncate font-mono text-[11px]">{chg.path.split('/').pop()}</span>
                          {chg.staged && (
                            <span
                              className="rounded bg-emerald-500/15 px-1 font-mono text-[9px] text-emerald-300"
                              title="Staged"
                            >
                              S
                            </span>
                          )}
                        </div>
                        <div className="truncate font-mono text-[9.5px] text-muted-foreground/75">{chg.path}</div>
                      </div>
                      <span className="shrink-0 font-mono text-[10px] space-x-1">
                        <span className="text-emerald-400">+{chg.additions}</span>
                        <span className="text-rose-400">-{chg.deletions}</span>
                      </span>
                    </button>
                    {transport && projectId && (
                      <div className="flex shrink-0 items-center gap-0.5">
                        {chg.staged && (
                          <button
                            type="button"
                            disabled={gitBusy}
                            aria-label={`Unstage ${chg.path}`}
                            title="Unstage file"
                            onClick={() =>
                              void runGitAction('unstage', { paths: [chg.path] }, `Unstaged ${chg.path.split('/').pop()}`)
                            }
                            className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-background/70 hover:text-amber-300 cursor-pointer"
                          >
                            <Minus className="h-3 w-3" />
                          </button>
                        )}
                        {(chg.unstaged || chg.status === '?') && (
                          <button
                            type="button"
                            disabled={gitBusy}
                            aria-label={`Stage ${chg.path}`}
                            title="Stage file"
                            onClick={() =>
                              void runGitAction('stage', { paths: [chg.path] }, `Staged ${chg.path.split('/').pop()}`)
                            }
                            className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-background/70 hover:text-emerald-300 cursor-pointer"
                          >
                            <Plus className="h-3 w-3" />
                          </button>
                        )}
                        <button
                          type="button"
                          disabled={gitBusy}
                          aria-label={`Discard ${chg.path}`}
                          title="Discard changes"
                          onClick={() => setFileModal({ kind: 'discard', paths: [chg.path] })}
                          className="flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-background/70 hover:text-rose-300 cursor-pointer"
                        >
                          <RotateCcw className="h-3 w-3" />
                        </button>
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>
        )}

        {activeTab === 'todo' && (
          <div className="space-y-4 px-1">
            {/* Active Agent Watchers & Self-Wake Timers */}
            <WatchersCard
              transport={transport}
              projectId={projectId}
              threadId={threadId}
            />

            {/* Thread TODOs */}
            <section className="space-y-1.5">
              <div className="flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                <span>Thread TODOs</span>
                <span>{todos.filter((item) => item.Status === 'done').length}/{todos.length}</span>
              </div>

              {onCreateTodo && (
                <form
                  className="flex gap-1"
                  onSubmit={(e) => {
                    e.preventDefault();
                    if (!newTodoTitle.trim()) return;
                    onCreateTodo(newTodoTitle.trim());
                    dispatch({ type: 'clear_new_todo_title' });
                  }}
                >
                  <Input
                    value={newTodoTitle}
                    onChange={(e) => dispatch({ type: 'set_new_todo_title', title: e.target.value })}
                    placeholder="Add handover TODO..."
                    className="h-6 text-[11px]"
                  />
                  <Button type="submit" size="icon-sm" variant="secondary" aria-label="Add todo">
                    <Plus className="h-3 w-3" />
                  </Button>
                </form>
              )}

              <div className="space-y-1">
                {todos.map((item) => {
                  const done = item.Status === 'done';
                  return (
                    <div
                      key={item.ID}
                      className="group flex items-start gap-2 rounded-md border border-border/60 bg-card/70 px-2 py-1.5 text-xs"
                    >
                      <button
                        type="button"
                        onClick={() => onToggleTodo?.(item)}
                        className="mt-0.5 text-muted-foreground hover:text-primary cursor-pointer"
                        aria-label={`Toggle ${item.Title}`}
                      >
                        {done ? (
                          <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
                        ) : (
                          <Circle className="h-3.5 w-3.5" />
                        )}
                      </button>
                      <div className="min-w-0 flex-1">
                        <div className={cn('text-[11.5px] leading-snug', done && 'line-through text-muted-foreground')}>
                          {item.Title}
                        </div>
                        {item.OwnerBotID && (
                          <span className="font-mono text-[10px] text-violet-300/80">@{item.OwnerBotID}</span>
                        )}
                      </div>
                      {onDeleteTodo && (
                        <button
                          type="button"
                          onClick={() => onDeleteTodo(item.ID)}
                          className="opacity-0 group-hover:opacity-100 text-muted-foreground hover:text-destructive cursor-pointer"
                          aria-label={`Delete ${item.Title}`}
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      )}
                    </div>
                  );
                })}
              </div>
            </section>

            {/* Latest Handover Checkpoint */}
            {handovers.length > 0 && (
              <section className="space-y-1.5">
                <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Latest Handover
                </div>
                <div className="rounded-md border border-border/70 bg-card/80 p-2.5 space-y-1 text-[11px]">
                  <div className="flex items-center justify-between">
                    <Badge variant="default" className="font-mono text-[9.5px]">
                      #{handovers[0].Sequence} · @{handovers[0].AuthorID}
                    </Badge>
                    <span className="text-[10px] text-muted-foreground">
                      {formatRelativeTime(handovers[0].CreatedAt)}
                    </span>
                  </div>
                  <p className="text-foreground/95 font-medium">{handovers[0].Summary}</p>
                  {handovers[0].NextStep && (
                    <p className="text-muted-foreground">
                      <span className="text-violet-300">Next:</span> {handovers[0].NextStep}
                    </p>
                  )}
                </div>
              </section>
            )}

            {/* Project Memory */}
            <section className="space-y-1.5">
              <div className="flex items-center justify-between gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                <span className="flex items-center gap-1.5">
                  <Brain className="h-3 w-3 text-violet-400" />
                  <span>Project Memory ({memoryRecords.length})</span>
                </span>
                {onOpenMemoryInspector && (
                  <button
                    type="button"
                    onClick={onOpenMemoryInspector}
                    className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-medium normal-case tracking-normal text-violet-300 hover:bg-violet-500/15 transition-colors cursor-pointer"
                  >
                    Inspect →
                  </button>
                )}
              </div>
              <div className="space-y-1.5">
                {memoryRecords.length === 0 ? (
                  <div className="text-[11px] text-muted-foreground/70">No memory records yet</div>
                ) : (
                  memoryRecords.map((rec) => (
                    <div
                      key={rec.id}
                      className="rounded-md border border-border/60 bg-card/60 p-2 space-y-1 text-[11px]"
                    >
                      <div className="flex items-center gap-1.5">
                        <Badge variant="info">{rec.category}</Badge>
                        {rec.approved && <Badge variant="success">verified</Badge>}
                      </div>
                      <p className="text-foreground/90 leading-snug">{rec.content}</p>
                    </div>
                  ))
                )}
              </div>
            </section>
          </div>
        )}

        {activeTab === 'notes' && (
          <div className="space-y-2 px-1">
            {(creatingNote || editingNoteId) && (
              <div className="rounded-md border border-primary/40 bg-card p-2.5 space-y-2">
                <Input
                  value={noteTitle}
                  onChange={(e) => dispatch({ type: 'set_note_title', title: e.target.value })}
                  placeholder="Note title..."
                  className="h-7 text-xs font-medium"
                />
                <Textarea
                  rows={5}
                  value={noteContent}
                  onChange={(e) => dispatch({ type: 'set_note_content', content: e.target.value })}
                  placeholder="Write Markdown note..."
                  className="font-mono text-[11px]"
                />
                <div className="flex justify-end gap-1.5">
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={noteFeedback.status === 'saving'}
                    onClick={() => {
                      noteFeedback.reset();
                      dispatch({ type: 'close_note_editor' });
                    }}
                  >
                    Cancel
                  </Button>
                  <Button
                    size="sm"
                    disabled={noteFeedback.status === 'saving' || !noteTitle.trim()}
                    onClick={async () => {
                      if (!noteTitle.trim()) return;
                      const ok = await noteFeedback.run(async () => {
                        if (creatingNote && onCreateNote) {
                          await onCreateNote(noteTitle.trim(), noteContent);
                        } else if (editingNoteId && onUpdateNote) {
                          const target = notes.find((n) => n.ID === editingNoteId);
                          if (target) await onUpdateNote(target, noteTitle.trim(), noteContent);
                        }
                      });
                      if (ok) {
                        dispatch({ type: 'close_note_editor' });
                      }
                    }}
                  >
                    {noteFeedback.status === 'saving' ? 'Saving…' : t(locale, 'action.save')}
                  </Button>
                </div>
                {noteFeedback.status === 'error' && noteFeedback.error && (
                  <div className="rounded border border-destructive/40 bg-destructive/10 px-2 py-1 text-[10.5px] text-destructive">
                    {noteFeedback.error}
                  </div>
                )}
              </div>
            )}

            {notes.length === 0 && !creatingNote ? (
              <div className="py-6 text-center text-xs text-muted-foreground">No notes yet</div>
            ) : (
              notes.map((note) => (
                <div
                  key={note.ID}
                  className="rounded-md border border-border/70 bg-card/70 p-2.5 space-y-1.5 hover:border-border transition-colors"
                >
                  <div className="flex items-center justify-between gap-1">
                    <button
                      type="button"
                      onClick={() => onOpenNotesEditor?.(note.ID)}
                      className={cn(
                        'flex items-center gap-1.5 text-xs font-semibold text-foreground truncate text-left',
                        onOpenNotesEditor && 'hover:text-violet-300 transition-colors cursor-pointer',
                      )}
                    >
                      {note.Pinned && <Pin className="h-3 w-3 text-violet-400 shrink-0" />}
                      <span className="truncate">{note.Title}</span>
                    </button>
                    <div className="flex items-center gap-0.5 shrink-0">
                      {onOpenNotesEditor && (
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-6 px-1.5 text-[10.5px]"
                          onClick={() => onOpenNotesEditor(note.ID)}
                        >
                          Open
                        </Button>
                      )}
                      {onUpdateNote && (
                        <Button
                          size="sm"
                          variant="ghost"
                          className="h-6 px-1.5 text-[10.5px]"
                          onClick={() => dispatch({ type: 'start_edit_note', note })}
                        >
                          Edit
                        </Button>
                      )}
                    </div>
                  </div>
                  <div className="max-h-32 overflow-hidden">
                    <MarkdownPreview
                      content={note.Content}
                      onOpenFile={onSelectFile}
                      className="text-[11px] space-y-1.5"
                    />
                  </div>
                </div>
              ))
            )}
          </div>
        )}

        {activeTab === 'pr' && (
          <div className="space-y-4 px-1">
            {/* Live GitHub & GitLab PR/MR Monitor */}
            <PRMonitorPanel
              projectId={projectId}
              threadId={threadId}
              worktreeId={worktreeId}
              monitor={prMonitor.monitor}
              cachedPullRequests={pullRequests}
              loading={prMonitor.loading}
              error={prMonitor.error}
              bots={bots}
              onRefresh={transport && projectId ? prMonitor.refresh : undefined}
              onCreateOrUpdatePR={
                transport && projectId
                  ? (targetProjectId, payload) => prMonitor.createOrUpdate.mutateAsync({ targetProjectId, payload })
                  : undefined
              }
              onGeneratePRDraft={
                transport && projectId
                  ? (targetProjectId, payload) => prMonitor.generateDraft.mutateAsync({ targetProjectId, payload })
                  : undefined
              }
              onReplyComment={
                transport && projectId
                  ? (targetProjectId, number, payload) =>
                      prMonitor.replyComment.mutateAsync({ targetProjectId, number, payload })
                  : undefined
              }
              onPrepareMergeIntent={
                transport && projectId
                  ? (targetProjectId, number, payload) =>
                      prMonitor.prepareMergeIntent.mutateAsync({ targetProjectId, number, payload })
                  : undefined
              }
              onMergePRHuman={
                transport && projectId
                  ? (targetProjectId, number, payload) =>
                      prMonitor.mergePR.mutateAsync({ targetProjectId, number, payload })
                  : undefined
              }
              onForwardToBotChat={onForwardPRToChat}
              onOpenCredentialsSettings={onOpenCredentialsSettings}
            />

            {/* Cross-links / Story */}
            <section className="space-y-1.5">
              <div className="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                <BookOpen className="h-3 w-3" />
                <span>Linked Stories & Entities</span>
              </div>
              {crossLinks.length === 0 ? (
                <div className="text-[11px] text-muted-foreground/70">No linked stories</div>
              ) : (
                <div className="space-y-1">
                  {crossLinks.map((lnk) => (
                    <div
                      key={lnk.ID}
                      className="flex items-center justify-between rounded border border-border/60 bg-card/60 px-2 py-1 text-[11px]"
                    >
                      <span className="font-mono text-violet-300">{lnk.ToID}</span>
                      <Badge variant="secondary">{lnk.Relation}</Badge>
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* Verification Evidence */}
            <section className="space-y-1.5">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Verification Evidence
              </div>
              {verifications.length === 0 ? (
                <div className="text-[11px] text-muted-foreground/70">No verification runs recorded</div>
              ) : (
                verifications.map((ver) => (
                  <div key={ver.ID} className="rounded-md border border-border/60 bg-card/60 p-2 space-y-1 text-[11px]">
                    <div className="flex items-center justify-between">
                      <Badge variant={ver.Status === 'passed' ? 'success' : 'destructive'}>
                        {ver.Kind} · {ver.Status}
                      </Badge>
                      <span className="font-mono text-[10px] text-muted-foreground">
                        {(ver.DurationMS / 1000).toFixed(1)}s
                      </span>
                    </div>
                    <div className="font-mono text-[10px] text-foreground/85 truncate">{ver.Command}</div>
                    <div className="text-[10.5px] text-muted-foreground">{ver.Summary}</div>
                  </div>
                ))
              )}
            </section>
          </div>
        )}
      </div>
      {/* File CRUD & Git Discard Dialog */}
      {fileModal && (
        <Dialog open onOpenChange={(open) => !open && !fileModalBusy && setFileModal(null)}>
          <DialogContent dismissible={!fileModalBusy} className="max-w-sm gap-3 p-4">
            <DialogTitle className="text-sm">
              {fileModal.kind === 'create'
                ? fileModal.isDir
                  ? 'New Folder'
                  : 'New File'
                  : fileModal.kind === 'delete'
                    ? `Delete ${fileModal.isDir ? 'folder' : 'file'}?`
                    : fileModal.all
                      ? 'Discard all changes?'
                      : 'Discard file changes?'}
            </DialogTitle>
            <DialogDescription className="text-xs break-all">
              {fileModal.kind === 'create'
                ? 'Enter a worktree-relative path (nested parent folders are created automatically).'
                  : fileModal.kind === 'delete'
                    ? `Permanently delete ${fileModal.path}? This cannot be undone.`
                    : fileModal.all
                      ? 'Revert all changes that are not staged and delete all untracked files in this worktree? This cannot be undone.'
                      : `Revert changes to ${fileModal.paths?.[0]}? Unsaved edits or untracked content will be lost.`}
            </DialogDescription>

            {fileModal.kind === 'create' ? (
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  void runFileModalSubmit();
                }}
                className="space-y-3"
              >
                <Input
                  autoFocus
                  value={fileModalInput}
                  onChange={(e) => setFileModalInput(e.target.value)}
                  placeholder={fileModal.isDir ? 'src/components' : 'src/example.ts'}
                  aria-label="Target path"
                  className="h-8 font-mono text-xs"
                  disabled={fileModalBusy}
                />
                <div className="flex justify-end gap-2">
                  <Button type="button" size="sm" variant="ghost" disabled={fileModalBusy} onClick={() => setFileModal(null)}>
                    Cancel
                  </Button>
                  <Button type="submit" size="sm" disabled={fileModalBusy || !fileModalInput.trim()}>
                    {fileModalBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
                    <span>Create</span>
                  </Button>
                </div>
              </form>
            ) : (
              <div className="flex justify-end gap-2 pt-1">
                <Button type="button" size="sm" variant="ghost" disabled={fileModalBusy} onClick={() => setFileModal(null)}>
                  Cancel
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="destructive"
                  disabled={fileModalBusy}
                  onClick={() => void runFileModalSubmit()}
                >
                  {fileModalBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
                  <span>{fileModal.kind === 'delete' ? 'Delete' : 'Discard'}</span>
                </Button>
              </div>
            )}
          </DialogContent>
        </Dialog>
      )}
    </aside>
  );
}

const FOLDER_ICON = <Folder className="h-3.5 w-3.5 shrink-0 text-violet-400/80" />;
const OPEN_FOLDER_ICON = <FolderOpen className="h-3.5 w-3.5 shrink-0 text-violet-400/80" />;
const FILE_ICON = <File className="h-3.5 w-3.5 shrink-0 text-sky-400/75" />;

interface TreeCRUDActions {
  onNewFileIn: (dir: string) => void;
  onCopyPath: (path: string) => void;
  onRename: (path: string) => void;
  onDelete: (path: string, isDir: boolean) => void;
}

function fileTreeItems(
  entries: TreeEntryDTO[],
  loadedDirs: Record<string, TreeEntryDTO[]>,
  actions?: TreeCRUDActions,
): TreeItem[] {
  return entries.map((entry) => {
    const isDir = entry.kind === 'dir';
    const detail = actions ? (
      <span
        className="hidden items-center gap-0.5 group-hover:inline-flex"
        onClick={(e) => e.stopPropagation()}
      >
        {isDir && (
          <button
            type="button"
            title={`New file in ${entry.path}`}
            aria-label={`New file in ${entry.path}`}
            onClick={() => actions.onNewFileIn(entry.path)}
            className="rounded p-0.5 text-muted-foreground hover:bg-background/80 hover:text-foreground cursor-pointer"
          >
            <FilePlus className="h-2.5 w-2.5" />
          </button>
        )}
        <button
          type="button"
          title={`Copy relative path (${entry.path})`}
          aria-label={`Copy path ${entry.path}`}
          onClick={() => actions.onCopyPath(entry.path)}
          className="rounded p-0.5 text-muted-foreground hover:bg-background/80 hover:text-foreground cursor-pointer"
        >
          <Copy className="h-2.5 w-2.5" />
        </button>
        <button
          type="button"
          title={`Rename ${entry.name}`}
          aria-label={`Rename ${entry.path}`}
          onClick={() => actions.onRename(entry.path)}
          className="rounded p-0.5 text-muted-foreground hover:bg-background/80 hover:text-foreground cursor-pointer"
        >
          <Pencil className="h-2.5 w-2.5" />
        </button>
        <button
          type="button"
          title={`Delete ${entry.name}`}
          aria-label={`Delete ${entry.path}`}
          onClick={() => actions.onDelete(entry.path, isDir)}
          className="rounded p-0.5 text-muted-foreground hover:bg-background/80 hover:text-rose-300 cursor-pointer"
        >
          <Trash2 className="h-2.5 w-2.5" />
        </button>
      </span>
    ) : undefined;

    if (!isDir) {
      return { id: entry.path, label: entry.name, icon: FILE_ICON, detail };
    }
    const children = entry.children?.length ? entry.children : loadedDirs[entry.path];
    return {
      id: entry.path,
      label: entry.name,
      icon: FOLDER_ICON,
      openIcon: OPEN_FOLDER_ICON,
      detail,
      expandable: true,
      children: children ? fileTreeItems(children, loadedDirs, actions) : entry.has_children ? undefined : [],
    };
  });
}
