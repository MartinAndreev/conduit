import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Check,
  ChevronDown,
  ChevronRight,
  CornerDownLeft,
  FolderGit2,
  FolderOpen,
  FolderPlus,
  GitBranch,
  Loader2,
  Type,
  X,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { cn } from '@/shared/lib/utils';
import type { EffectiveBotProfile } from '@/shared/api/types';

export interface CreateProjectModalInput {
  path: string;
  name?: string;
  selectedBotIds: string[];
  initialThreadTitle?: string;
  defaultAddressing: 'all' | 'default_bot';
  createIfMissing: boolean;
  initGit: boolean;
}

export interface CreateProjectModalProps {
  open: boolean;
  bots: EffectiveBotProfile[];
  onClose: () => void;
  onCreate: (input: CreateProjectModalInput) => Promise<{ projectName?: string } | void> | void;
  onPickDirectory?: () => Promise<string>;
}

function basenameOfPath(rawPath: string): string {
  const cleaned = rawPath.trim().replace(/[\\/]+$/, '');
  if (!cleaned || cleaned === '~' || cleaned === '/') return '';
  const parts = cleaned.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] ?? '';
}

export function CreateProjectModal({
  open,
  bots,
  onClose,
  onCreate,
  onPickDirectory,
}: CreateProjectModalProps) {
  const enabledBots = useMemo(() => bots.filter((b) => b.enabled), [bots]);

  const [path, setPath] = useState('');
  const [name, setName] = useState('');
  const [selectedBotIds, setSelectedBotIds] = useState<string[]>([]);
  const [initialThreadTitle, setInitialThreadTitle] = useState('General');
  const [defaultAddressing, setDefaultAddressing] = useState<'all' | 'default_bot'>('all');
  const [createIfMissing, setCreateIfMissing] = useState(false);
  const [initGit, setInitGit] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [createMore, setCreateMore] = useState(false);
  const [pickingDir, setPickingDir] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [createdNotice, setCreatedNotice] = useState<string | null>(null);

  const formRef = useRef<HTMLFormElement | null>(null);

  const hasNativePicker = Boolean(onPickDirectory || (typeof window !== 'undefined' && window.go?.main?.App?.PickDirectory));

  useEffect(() => {
    if (!open) return;
    setPath('');
    setName('');
    setSelectedBotIds(enabledBots.map((b) => b.id));
    setInitialThreadTitle('General');
    setDefaultAddressing('all');
    setCreateIfMissing(false);
    setInitGit(false);
    setAdvancedOpen(false);
    setSubmitting(false);
    setError(null);
    setCreatedNotice(null);
  }, [open, enabledBots]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) {
        e.preventDefault();
        onClose();
      } else if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !submitting) {
        e.preventDefault();
        formRef.current?.requestSubmit();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, submitting, onClose]);

  if (!open) return null;

  const derivedName = basenameOfPath(path);
  const missingDirError = Boolean(error && /no such file or directory|does not exist|missing/i.test(error));

  const toggleBot = (botId: string) => {
    setSelectedBotIds((prev) =>
      prev.includes(botId) ? prev.filter((id) => id !== botId) : [...prev, botId],
    );
  };

  const handleBrowseDirectory = async () => {
    const picker = onPickDirectory ?? window.go?.main?.App?.PickDirectory;
    if (!picker || pickingDir || submitting) return;
    setPickingDir(true);
    setError(null);
    try {
      const picked = await picker();
      if (picked && picked.trim()) {
        setPath(picked.trim());
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPickingDir(false);
    }
  };

  const submitWith = async (overrideCreateIfMissing?: boolean) => {
    const trimmedPath = path.trim();
    if (!trimmedPath) {
      setError('Select or enter a project folder path.');
      return;
    }
    setSubmitting(true);
    setError(null);
    setCreatedNotice(null);
    const shouldCreate = overrideCreateIfMissing ?? createIfMissing;
    try {
      const result = await Promise.resolve(
        onCreate({
          path: trimmedPath,
          name: name.trim() || undefined,
          selectedBotIds,
          initialThreadTitle: initialThreadTitle.trim() || undefined,
          defaultAddressing,
          createIfMissing: shouldCreate,
          initGit,
        }),
      );
      if (createMore) {
        const addedLabel = result?.projectName || name.trim() || derivedName || trimmedPath;
        setCreatedNotice(`Added "${addedLabel}"`);
        setPath('');
        setName('');
        setInitialThreadTitle('General');
        setCreateIfMissing(false);
        setInitGit(false);
      } else {
        onClose();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    void submitWith();
  };

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 backdrop-blur-[2px] p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Create project"
        className="w-full max-w-[490px] rounded-2xl border border-border/90 bg-panel text-foreground shadow-2xl overflow-hidden"
      >
        {/* Header */}
        <div className="flex items-start justify-between px-5 pt-4 pb-3">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary/15 text-primary">
              <FolderGit2 className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-[15px] font-semibold tracking-tight leading-snug">Create project</h2>
              <p className="text-[11px] text-muted-foreground">
                Add a local repository or folder and pick its active bots
              </p>
            </div>
          </div>
          <Button
            size="icon-sm"
            variant="ghost"
            onClick={onClose}
            disabled={submitting}
            aria-label="Close modal"
            className="text-muted-foreground hover:text-foreground -mt-0.5 -mr-1"
          >
            <X className="h-4 w-4" />
          </Button>
        </div>

        <form ref={formRef} onSubmit={handleSubmit} className="space-y-4 px-5 pb-4 text-xs">
          {error && (
            <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-[11px] text-destructive space-y-2">
              <p className="break-words">{error}</p>
              {missingDirError && !createIfMissing && (
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => {
                    setCreateIfMissing(true);
                    void submitWith(true);
                  }}
                  className="inline-flex items-center gap-1.5 rounded-md border border-destructive/40 bg-background/70 px-2.5 py-1 text-[11px] font-medium text-foreground hover:bg-background cursor-pointer"
                >
                  <FolderPlus className="h-3.5 w-3.5 text-primary" />
                  <span>Create folder &amp; retry</span>
                </button>
              )}
            </div>
          )}

          {createdNotice && (
            <div className="flex items-center gap-2 rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-3 py-2 text-[11px] text-emerald-300">
              <Check className="h-3.5 w-3.5 shrink-0" />
              <span>{createdNotice}</span>
            </div>
          )}

          {/* Project Folder */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label htmlFor="create-project-path" className="text-[11.5px] font-medium text-foreground/85">
                Project folder
              </label>
              {hasNativePicker && (
                <button
                  type="button"
                  onClick={() => void handleBrowseDirectory()}
                  disabled={pickingDir || submitting}
                  className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground cursor-pointer disabled:opacity-50"
                  title="Choose local folder"
                >
                  {pickingDir ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <FolderPlus className="h-3.5 w-3.5" />
                  )}
                  <span>Browse…</span>
                </button>
              )}
            </div>
            <div className="flex items-center gap-1.5">
              <div className="relative flex-1">
                <FolderOpen className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-muted-foreground" />
                <Input
                  id="create-project-path"
                  autoFocus
                  required
                  value={path}
                  onChange={(e) => setPath(e.target.value)}
                  placeholder="~/Projects/my-app"
                  className="h-8.5 pl-8 pr-2.5 font-mono text-[11.5px] bg-background/85 border-border/90"
                />
              </div>
              {hasNativePicker && (
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  onClick={() => void handleBrowseDirectory()}
                  disabled={pickingDir || submitting}
                  className="h-8.5 shrink-0 px-2.5 text-[11px]"
                >
                  {pickingDir ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : 'Choose'}
                </Button>
              )}
            </div>
          </div>

          {/* Project Name [Optional] */}
          <div className="space-y-1.5">
            <label htmlFor="create-project-name" className="block text-[11.5px] font-medium text-foreground/85">
              Project name <span className="font-normal text-muted-foreground">[Optional]</span>
            </label>
            <div className="relative">
              <Type className="pointer-events-none absolute left-2.5 top-2.5 h-3.5 w-3.5 text-muted-foreground" />
              <Input
                id="create-project-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={derivedName || 'Derived from folder name'}
                className="h-8.5 pl-8 pr-2.5 text-xs bg-background/85 border-border/90"
              />
            </div>
          </div>

          {/* Project Bots */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <label className="text-[11.5px] font-medium text-foreground/85">
                Project bots{' '}
                <span className="font-normal text-muted-foreground">
                  ({selectedBotIds.length}/{enabledBots.length})
                </span>
              </label>
              <div className="flex items-center gap-2.5 text-[11px]">
                <button
                  type="button"
                  onClick={() => setSelectedBotIds(enabledBots.map((b) => b.id))}
                  className="text-primary hover:underline cursor-pointer"
                >
                  All
                </button>
                <button
                  type="button"
                  onClick={() => setSelectedBotIds([])}
                  className="text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  None
                </button>
              </div>
            </div>

            <div className="max-h-44 space-y-1 overflow-y-auto rounded-lg border border-border/80 bg-background/50 p-1.5">
              {enabledBots.length === 0 ? (
                <div className="py-3 text-center text-[11px] text-muted-foreground">
                  No enabled bots yet — you can add bots later from Settings.
                </div>
              ) : (
                enabledBots.map((bot) => {
                  const selected = selectedBotIds.includes(bot.id);
                  return (
                    <button
                      key={bot.id}
                      type="button"
                      onClick={() => toggleBot(bot.id)}
                      className={cn(
                        'w-full flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                        selected
                          ? 'bg-primary/15 text-foreground ring-1 ring-primary/35'
                          : 'hover:bg-accent/50 text-muted-foreground',
                      )}
                    >
                      <span
                        className={cn(
                          'flex h-4 w-4 shrink-0 items-center justify-center rounded border',
                          selected
                            ? 'border-primary bg-primary text-primary-foreground'
                            : 'border-border bg-background',
                        )}
                      >
                        {selected && <Check className="h-3 w-3" />}
                      </span>
                      <Avatar label={bot.avatar || bot.name} src={bot.avatar_image || undefined} size="xs" />
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-[11.5px] font-medium text-foreground">{bot.name}</div>
                        <div className="truncate font-mono text-[9.5px] text-muted-foreground">
                          {bot.handle} · {bot.role}
                        </div>
                      </div>
                      {bot.mapping?.harness && (
                        <span className="shrink-0 rounded border border-border/70 bg-background/60 px-1.5 py-0.5 font-mono text-[9.5px] text-muted-foreground">
                          {bot.mapping.harness}
                        </span>
                      )}
                    </button>
                  );
                })
              )}
            </div>
            <p className="text-[10.5px] text-muted-foreground">
              Unchecked bots are excluded from this project. You can change membership anytime in the sidebar.
            </p>
          </div>

          {/* Starter Thread [Optional] */}
          <div className="space-y-1.5">
            <label htmlFor="create-project-thread" className="block text-[11.5px] font-medium text-foreground/85">
              Initial thread <span className="font-normal text-muted-foreground">[Optional]</span>
            </label>
            <Input
              id="create-project-thread"
              value={initialThreadTitle}
              onChange={(e) => setInitialThreadTitle(e.target.value)}
              placeholder="Leave empty to add project without creating a thread"
              className="h-8.5 text-xs bg-background/85 border-border/90"
            />
          </div>

          {/* Advanced collapsible section */}
          <div>
            <button
              type="button"
              onClick={() => setAdvancedOpen((v) => !v)}
              className="inline-flex items-center gap-1 text-[11.5px] font-medium text-muted-foreground hover:text-foreground cursor-pointer"
            >
              <span>Advanced</span>
              {advancedOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
            </button>

            {advancedOpen && (
              <div className="mt-2.5 space-y-3 rounded-lg border border-border/75 bg-background/40 p-3">
                <div className="flex items-center justify-between gap-3">
                  <div>
                    <div className="text-[11.5px] font-medium text-foreground">Create folder if missing</div>
                    <div className="text-[10.5px] text-muted-foreground">
                      Automatically create the directory on disk if it doesn&apos;t exist yet
                    </div>
                  </div>
                  <Switch
                    checked={createIfMissing}
                    onCheckedChange={setCreateIfMissing}
                    aria-label="Create folder if missing"
                  />
                </div>

                <div className="flex items-center justify-between gap-3">
                  <div className="flex items-start gap-1.5">
                    <GitBranch className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                    <div>
                      <div className="text-[11.5px] font-medium text-foreground">Initialize Git repository</div>
                      <div className="text-[10.5px] text-muted-foreground">
                        Run <code className="font-mono text-[10px]">git init</code> if no <code className="font-mono text-[10px]">.git</code> directory exists
                      </div>
                    </div>
                  </div>
                  <Switch
                    checked={initGit}
                    onCheckedChange={setInitGit}
                    aria-label="Initialize Git repository"
                  />
                </div>

                {initialThreadTitle.trim() && (
                  <div className="space-y-1.5 pt-1 border-t border-border/60">
                    <div className="text-[11px] font-medium text-muted-foreground">
                      Initial thread messages without @mention
                    </div>
                    <div className="grid grid-cols-2 gap-1.5">
                      <button
                        type="button"
                        onClick={() => setDefaultAddressing('all')}
                        className={cn(
                          'rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition-colors cursor-pointer',
                          defaultAddressing === 'all'
                            ? 'border-primary/60 bg-primary/15 text-foreground'
                            : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                        )}
                      >
                        All project bots
                      </button>
                      <button
                        type="button"
                        disabled={selectedBotIds.length === 0}
                        onClick={() => setDefaultAddressing('default_bot')}
                        className={cn(
                          'rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition-colors cursor-pointer disabled:opacity-45',
                          defaultAddressing === 'default_bot'
                            ? 'border-primary/60 bg-primary/15 text-foreground'
                            : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                        )}
                      >
                        Only @mentioned / 1st bot
                      </button>
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Footer: Orca-inspired Create more toggle + Create ⌘↵ CTA */}
          <div className="flex items-center justify-between gap-3 border-t border-border/70 pt-3.5">
            <label className="inline-flex items-center gap-2 text-[11.5px] text-muted-foreground cursor-pointer select-none">
              <Switch checked={createMore} onCheckedChange={setCreateMore} aria-label="Create more" />
              <span>Create more</span>
            </label>

            <div className="flex items-center gap-2">
              <Button type="button" size="sm" variant="ghost" onClick={onClose} disabled={submitting}>
                Cancel
              </Button>
              <Button
                type="submit"
                size="sm"
                disabled={submitting || !path.trim()}
                className="gap-1.5 px-3.5"
              >
                {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                <span>Create</span>
                <kbd className="inline-flex items-center gap-0.5 rounded bg-primary-foreground/15 px-1.5 py-0.5 font-mono text-[10px] leading-none">
                  <span>⌘</span>
                  <CornerDownLeft className="h-2.5 w-2.5" />
                </kbd>
              </Button>
            </div>
          </div>
        </form>
      </div>
    </div>,
    document.body,
  );
}
