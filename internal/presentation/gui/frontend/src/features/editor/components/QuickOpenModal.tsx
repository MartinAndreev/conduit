import { useEffect, useMemo, useRef, useState } from 'react';
import { FileCode2, Loader2, Search } from 'lucide-react';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import type { DaemonTransport } from '@/shared/api/http';
import { cn } from '@/shared/lib/utils';
import { createEditorQueries } from '../api/queries';
import { fuzzyScorePath } from '../lib/editorCache';

export interface QuickOpenModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  transport?: DaemonTransport | null;
  projectId?: string;
  worktreeId?: string;
  openTabs?: string[];
  recentFiles?: string[];
  onSelectFile: (path: string, line?: number) => void;
}

export function QuickOpenModal({
  open,
  onOpenChange,
  transport,
  projectId,
  worktreeId,
  openTabs = [],
  recentFiles = [],
  onSelectFile,
}: QuickOpenModalProps) {
  const [query, setQuery] = useState('');
  const [files, setFiles] = useState<string[]>([]);
  const [loading, setLoading] = useState(false);
  const [truncated, setTruncated] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setActiveIndex(0);
    window.setTimeout(() => inputRef.current?.focus(), 0);
  }, [open]);

  useEffect(() => {
    if (!open || !transport || !projectId) return;
    let cancelled = false;
    setLoading(true);
    const queries = createEditorQueries(transport);
    void queries
      .listFileIndex(projectId, worktreeId, 5000)
      .then((res) => {
        if (cancelled) return;
        setFiles(res.files ?? []);
        setTruncated(Boolean(res.truncated));
      })
      .catch(() => {
        if (!cancelled) setFiles([]);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, projectId, transport, worktreeId]);

  // Support `file.go:42` syntax just like VS Code!
  const { pathQuery, lineNumber } = useMemo(() => {
    const match = query.match(/^(.*?):(\d*)$/);
    if (match) {
      return { pathQuery: match[1].trim(), lineNumber: match[2] ? Math.max(1, parseInt(match[2], 10)) : undefined };
    }
    return { pathQuery: query.trim(), lineNumber: undefined };
  }, [query]);

  const ranked = useMemo(() => {
    const openSet = new Set(openTabs);
    const recentRank = new Map<string, number>();
    recentFiles.forEach((p, i) => recentRank.set(p, recentFiles.length - i));

    const allSet = new Set<string>([...openTabs, ...recentFiles, ...files]);
    const scored: Array<{ path: string; score: number; isOpen: boolean }> = [];
    for (const p of allSet) {
      const baseScore = fuzzyScorePath(p, pathQuery);
      if (baseScore < 0) continue;
      let bonus = 0;
      if (!pathQuery) {
        if (openSet.has(p)) bonus += 2000;
        bonus += (recentRank.get(p) ?? 0) * 100;
      } else {
        if (openSet.has(p)) bonus += 40;
        bonus += (recentRank.get(p) ?? 0) * 5;
      }
      scored.push({ path: p, score: baseScore + bonus, isOpen: openSet.has(p) });
    }
    scored.sort((a, b) => b.score - a.score || a.path.localeCompare(b.path));
    return scored.slice(0, 60);
  }, [files, openTabs, pathQuery, recentFiles]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  const pick = (index: number) => {
    const item = ranked[index];
    if (!item) return;
    onOpenChange(false);
    onSelectFile(item.path, lineNumber);
  };

  if (!open) return null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl gap-0 overflow-hidden p-0">
        <DialogTitle className="sr-only">Quick Open File</DialogTitle>
        <DialogDescription className="sr-only">
          Type to fuzzy-search files in the active worktree. Append :line to jump to a line.
        </DialogDescription>

        <div className="flex items-center gap-2 border-b border-border bg-panel/80 px-3 py-2.5">
          {loading ? (
            <Loader2 className="h-4 w-4 shrink-0 animate-spin text-muted-foreground" />
          ) : (
            <Search className="h-4 w-4 shrink-0 text-muted-foreground" />
          )}
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setActiveIndex((prev) => (ranked.length ? (prev + 1) % ranked.length : 0));
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setActiveIndex((prev) => (ranked.length ? (prev - 1 + ranked.length) % ranked.length : 0));
              } else if (e.key === 'Enter') {
                e.preventDefault();
                pick(activeIndex);
              }
            }}
            placeholder="Quick Open file by name (tip: add :42 to jump to line)…"
            aria-label="Quick Open file search"
            className="flex-1 bg-transparent font-mono text-xs text-foreground outline-none placeholder:text-muted-foreground"
          />
          <kbd className="rounded border border-border bg-background/70 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
            ESC
          </kbd>
        </div>

        <div className="max-h-80 overflow-y-auto py-1">
          {ranked.length === 0 ? (
            <div className="px-4 py-6 text-center text-xs text-muted-foreground">
              {loading ? 'Indexing worktree files…' : 'No matching files'}
            </div>
          ) : (
            ranked.map((item, idx) => {
              const slash = item.path.lastIndexOf('/');
              const base = slash >= 0 ? item.path.slice(slash + 1) : item.path;
              const dir = slash >= 0 ? item.path.slice(0, slash) : '';
              const selected = idx === activeIndex;
              return (
                <button
                  key={item.path}
                  type="button"
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={() => pick(idx)}
                  className={cn(
                    'flex w-full items-center gap-2 px-3 py-1.5 text-left font-mono text-xs cursor-pointer transition-colors',
                    selected ? 'bg-accent text-foreground' : 'text-foreground/85 hover:bg-accent/50',
                  )}
                >
                  <FileCode2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                  <span className="truncate font-medium">{base}</span>
                  {dir && <span className="truncate text-[10.5px] text-muted-foreground">{dir}</span>}
                  {item.isOpen && (
                    <span className="ml-auto shrink-0 rounded bg-violet-500/20 px-1.5 py-0.5 text-[9.5px] text-violet-200">
                      open
                    </span>
                  )}
                </button>
              );
            })
          )}
        </div>

        <div className="flex items-center justify-between border-t border-border/70 bg-panel/60 px-3 py-1.5 text-[10px] text-muted-foreground">
          <span>
            {files.length} indexed{truncated ? '+' : ''} · ↑↓ navigate · ↵ open
          </span>
          {lineNumber !== undefined && <span className="font-mono text-violet-300">Jump to line {lineNumber}</span>}
        </div>
      </DialogContent>
    </Dialog>
  );
}
