import { useEffect, useMemo, useRef, useState } from 'react';
import { Braces, Code2, Hash, Loader2, Pencil } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import type { LSPDocumentSymbolDTO } from '@/shared/api/types';
import { cn } from '@/shared/lib/utils';

export function GoToLineModal({
  open,
  maxLine,
  currentLine,
  onOpenChange,
  onJump,
}: {
  open: boolean;
  maxLine: number;
  currentLine: number;
  onOpenChange: (open: boolean) => void;
  onJump: (line: number, col?: number) => void;
}) {
  const [raw, setRaw] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setRaw(String(currentLine));
    window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    }, 0);
  }, [open, currentLine]);

  if (!open) return null;

  const submit = () => {
    const match = raw.trim().match(/^(\d+)(?::(\d+))?$/);
    if (!match) return;
    const line = Math.min(Math.max(1, maxLine), Math.max(1, parseInt(match[1], 10)));
    const col = match[2] ? Math.max(1, parseInt(match[2], 10)) : 1;
    onOpenChange(false);
    onJump(line, col);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-sm gap-3 p-4">
        <DialogTitle className="flex items-center gap-2 text-sm">
          <Hash className="h-4 w-4 text-violet-400" />
          <span>Go to Line</span>
        </DialogTitle>
        <DialogDescription className="text-xs">
          Enter a line number between 1 and {Math.max(1, maxLine)} (optional :column).
        </DialogDescription>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
          className="flex items-center gap-2"
        >
          <input
            ref={inputRef}
            value={raw}
            onChange={(e) => setRaw(e.target.value)}
            placeholder="42 or 42:10"
            aria-label="Line number"
            className="h-8 flex-1 rounded-md border border-input bg-background px-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <Button type="submit" size="sm">
            Go
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  );
}

interface FlatSymbol {
  name: string;
  detail?: string;
  kind: number;
  container?: string;
  line: number;
  col: number;
}

function flattenSymbols(list: LSPDocumentSymbolDTO[], parent?: string): FlatSymbol[] {
  const out: FlatSymbol[] = [];
  for (const s of list) {
    const pos = s.selection_range?.start ?? s.range?.start ?? { line: 0, character: 0 };
    out.push({
      name: s.name,
      detail: s.detail,
      kind: s.kind,
      container: parent || s.container_name,
      line: pos.line + 1,
      col: pos.character + 1,
    });
    if (s.children?.length) {
      out.push(...flattenSymbols(s.children, s.name));
    }
  }
  return out;
}

function symbolKindBadge(kind: number): string {
  switch (kind) {
    case 5:
      return 'class';
    case 6:
      return 'method';
    case 11:
      return 'iface';
    case 12:
      return 'fn';
    case 13:
      return 'var';
    case 14:
      return 'const';
    case 23:
      return 'struct';
    default:
      return 'sym';
  }
}

export function SymbolPaletteModal({
  open,
  loading,
  symbols,
  onOpenChange,
  onSelectSymbol,
}: {
  open: boolean;
  loading: boolean;
  symbols: LSPDocumentSymbolDTO[];
  onOpenChange: (open: boolean) => void;
  onSelectSymbol: (line: number, col: number) => void;
}) {
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setActiveIndex(0);
    window.setTimeout(() => inputRef.current?.focus(), 0);
  }, [open]);

  const flat = useMemo(() => flattenSymbols(symbols), [symbols]);
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return flat;
    return flat.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        (s.container && s.container.toLowerCase().includes(q)) ||
        (s.detail && s.detail.toLowerCase().includes(q)),
    );
  }, [flat, query]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  if (!open) return null;

  const pick = (index: number) => {
    const item = filtered[index];
    if (!item) return;
    onOpenChange(false);
    onSelectSymbol(item.line, item.col);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg gap-0 overflow-hidden p-0">
        <DialogTitle className="sr-only">Go to Symbol</DialogTitle>
        <DialogDescription className="sr-only">
          Filter functions, types, and symbols in the active file.
        </DialogDescription>
        <div className="flex items-center gap-2 border-b border-border bg-panel/80 px-3 py-2.5">
          {loading ? (
            <Loader2 className="h-4 w-4 shrink-0 animate-spin text-muted-foreground" />
          ) : (
            <Braces className="h-4 w-4 shrink-0 text-violet-400" />
          )}
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setActiveIndex((prev) => (filtered.length ? (prev + 1) % filtered.length : 0));
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setActiveIndex((prev) => (filtered.length ? (prev - 1 + filtered.length) % filtered.length : 0));
              } else if (e.key === 'Enter') {
                e.preventDefault();
                pick(activeIndex);
              }
            }}
            placeholder="Go to symbol in file (@)…"
            aria-label="Filter document symbols"
            className="flex-1 bg-transparent font-mono text-xs text-foreground outline-none placeholder:text-muted-foreground"
          />
        </div>
        <div className="max-h-72 overflow-y-auto py-1">
          {filtered.length === 0 ? (
            <div className="px-4 py-6 text-center text-xs text-muted-foreground">
              {loading ? 'Loading outline symbols…' : 'No symbols available for this file'}
            </div>
          ) : (
            filtered.map((s, idx) => (
              <button
                key={`${s.container ?? ''}:${s.name}:${s.line}:${idx}`}
                type="button"
                onMouseEnter={() => setActiveIndex(idx)}
                onClick={() => pick(idx)}
                className={cn(
                  'flex w-full items-center gap-2 px-3 py-1.5 text-left font-mono text-xs cursor-pointer',
                  idx === activeIndex ? 'bg-accent text-foreground' : 'text-foreground/85 hover:bg-accent/50',
                )}
              >
                <Code2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                <span className="truncate font-medium">{s.name}</span>
                {s.container && <span className="truncate text-[10px] text-muted-foreground">in {s.container}</span>}
                <span className="ml-auto shrink-0 rounded bg-accent/70 px-1.5 py-0.5 text-[9.5px] text-muted-foreground">
                  {symbolKindBadge(s.kind)} · L{s.line}
                </span>
              </button>
            ))
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

export function RenameSymbolModal({
  open,
  initialName,
  busy,
  onOpenChange,
  onConfirm,
}: {
  open: boolean;
  initialName: string;
  busy: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (newName: string) => void;
}) {
  const [name, setName] = useState(initialName);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setName(initialName);
    window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.select();
    }, 0);
  }, [open, initialName]);

  if (!open) return null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent dismissible={!busy} className="max-w-sm gap-3 p-4">
        <DialogTitle className="flex items-center gap-2 text-sm">
          <Pencil className="h-4 w-4 text-violet-400" />
          <span>Rename Symbol</span>
        </DialogTitle>
        <DialogDescription className="text-xs">
          Rename across all workspace files referencing this symbol via LSP.
        </DialogDescription>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!name.trim() || busy) return;
            onConfirm(name.trim());
          }}
          className="space-y-3"
        >
          <input
            ref={inputRef}
            value={name}
            onChange={(e) => setName(e.target.value)}
            aria-label="New symbol name"
            className="h-8 w-full rounded-md border border-input bg-background px-2.5 font-mono text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <div className="flex justify-end gap-2">
            <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" size="sm" disabled={busy || !name.trim()}>
              {busy ? (
                <>
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  <span>Renaming…</span>
                </>
              ) : (
                <span>Rename</span>
              )}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
