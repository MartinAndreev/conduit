import { FileCode2, X } from 'lucide-react';
import { HintTooltip } from '@/shared/ui/tooltip';
import { cn } from '@/shared/lib/utils';

export interface EditorTabBarProps {
  tabs: string[];
  activePath?: string;
  dirtyByPath?: Record<string, boolean>;
  errorCountByPath?: Record<string, number>;
  onSelectTab: (path: string) => void;
  onCloseTab: (path: string) => void;
  onCloseOtherTabs?: (keepPath: string) => void;
}

function fileBasename(p: string): string {
  const idx = p.lastIndexOf('/');
  return idx >= 0 ? p.slice(idx + 1) : p;
}

function parentFolderHint(p: string): string {
  const parts = p.split('/').filter(Boolean);
  if (parts.length <= 1) return '';
  return parts[parts.length - 2];
}

function languageAccent(path: string): string {
  const lower = path.toLowerCase();
  if (lower.endsWith('.go')) return 'text-sky-400';
  if (lower.endsWith('.ts') || lower.endsWith('.tsx')) return 'text-blue-400';
  if (lower.endsWith('.js') || lower.endsWith('.jsx')) return 'text-amber-300';
  if (lower.endsWith('.py')) return 'text-emerald-400';
  if (lower.endsWith('.rs')) return 'text-orange-400';
  if (lower.endsWith('.json') || lower.endsWith('.yaml') || lower.endsWith('.yml')) return 'text-yellow-300';
  if (lower.endsWith('.md')) return 'text-violet-300';
  return 'text-muted-foreground';
}

export function EditorTabBar({
  tabs,
  activePath,
  dirtyByPath = {},
  errorCountByPath = {},
  onSelectTab,
  onCloseTab,
  onCloseOtherTabs,
}: EditorTabBarProps) {
  if (tabs.length === 0) return null;

  // Count duplicate basenames so tabs like cmd/conduit/main.go vs cmd/conduit-gui/main.go
  // automatically show a compact parent directory hint.
  const nameCounts = new Map<string, number>();
  for (const t of tabs) {
    const base = fileBasename(t);
    nameCounts.set(base, (nameCounts.get(base) ?? 0) + 1);
  }

  return (
    <div
      role="tablist"
      aria-label="Open editor files"
      className="flex items-stretch border-b border-border/80 bg-panel/75 min-h-[30px] select-none"
    >
      <div className="flex flex-1 items-stretch overflow-x-auto no-scrollbar">
        {tabs.map((tabPath) => {
          const isActive = tabPath === activePath;
          const isDirty = Boolean(dirtyByPath[tabPath]);
          const errCount = errorCountByPath[tabPath] ?? 0;
          const base = fileBasename(tabPath);
          const duplicate = (nameCounts.get(base) ?? 0) > 1;
          const hint = duplicate ? parentFolderHint(tabPath) : '';

          return (
            <HintTooltip key={tabPath} label={<span className="font-mono">{tabPath}</span>}>
              <div
                role="tab"
                aria-selected={isActive}
                onClick={() => onSelectTab(tabPath)}
                onMouseDown={(e) => {
                  // Middle-click closes tab just like VS Code / browsers
                  if (e.button === 1) {
                    e.preventDefault();
                    onCloseTab(tabPath);
                  }
                }}
                className={cn(
                  'group relative flex items-center gap-1.5 border-r border-border/60 px-2.5 py-1 text-[11.5px] cursor-pointer shrink-0 max-w-[220px] transition-colors',
                  isActive
                    ? 'bg-background text-foreground'
                    : 'bg-transparent text-muted-foreground hover:bg-accent/40 hover:text-foreground/90',
                )}
              >
                {isActive && (
                  <span
                    aria-hidden="true"
                    className="pointer-events-none absolute inset-x-0 top-0 h-[2px] bg-primary"
                  />
                )}
                <FileCode2 className={cn('h-3 w-3 shrink-0', languageAccent(tabPath))} />
                <span className={cn('truncate font-mono text-[11px]', errCount > 0 && 'text-rose-300')}>
                  {base}
                </span>
                {hint && (
                  <span className="truncate font-mono text-[10px] text-muted-foreground/70">{hint}</span>
                )}
                {errCount > 0 && (
                  <span className="rounded bg-rose-500/20 px-1 font-mono text-[9.5px] text-rose-300 shrink-0">
                    {errCount}
                  </span>
                )}
                <button
                  type="button"
                  aria-label={`Close ${base}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onCloseTab(tabPath);
                  }}
                  className={cn(
                    'ml-0.5 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded transition-colors cursor-pointer hover:bg-accent hover:text-foreground',
                    isActive || isDirty ? 'opacity-100' : 'opacity-0 group-hover:opacity-100',
                  )}
                >
                  {isDirty ? (
                    <>
                      <span className="h-1.5 w-1.5 rounded-full bg-amber-400 group-hover:hidden" />
                      <X className="hidden h-3 w-3 group-hover:block" />
                    </>
                  ) : (
                    <X className="h-3 w-3" />
                  )}
                </button>
              </div>
            </HintTooltip>
          );
        })}
      </div>

      {tabs.length > 1 && activePath && onCloseOtherTabs && (
        <HintTooltip label="Close other open tabs">
          <button
            type="button"
            onClick={() => onCloseOtherTabs(activePath)}
            className="shrink-0 border-l border-border/60 px-2 text-[10px] text-muted-foreground hover:bg-accent/50 hover:text-foreground cursor-pointer transition-colors"
          >
            Close others
          </button>
        </HintTooltip>
      )}
    </div>
  );
}
