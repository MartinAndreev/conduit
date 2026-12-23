import { Copy, FileCode2, FileText, Files, RefreshCw, Search, Share2 } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useArtifactsState } from '@/hooks/useArtifactsState';
import { cn } from '@/lib/utils';
import type { ArtifactDTO } from '@/lib/types';

export interface ArtifactsViewProps {
  artifacts: ArtifactDTO[];
  onRefresh?: () => void;
  onShareFile?: () => void;
}

export function ArtifactsView({ artifacts, onRefresh, onShareFile }: ArtifactsViewProps) {
  const { state, dispatch, filtered, active } = useArtifactsState(artifacts);

  return (
    <div className="flex h-full flex-col bg-background text-foreground overflow-hidden">
      <header className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-border bg-panel/70 px-4">
        <div className="flex items-center gap-2">
          <Files className="h-4 w-4 text-violet-400" />
          <h1 className="text-xs font-semibold">Artifacts</h1>
          <Badge variant="secondary" className="font-mono text-[10px]">
            {artifacts.length}
          </Badge>
        </div>

        <div className="flex items-center gap-1.5">
          {onShareFile && (
            <Button size="sm" variant="outline" onClick={onShareFile}>
              <Share2 className="h-3 w-3" />
              <span>Share file</span>
            </Button>
          )}
          <Button size="icon-sm" variant="ghost" onClick={onRefresh} aria-label="Refresh artifacts">
            <RefreshCw className="h-3.5 w-3.5" />
          </Button>
        </div>
      </header>

      {artifacts.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center p-8 text-center space-y-2.5">
          <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-border bg-card text-muted-foreground">
            <Files className="h-5 w-5" />
          </div>
          <div className="text-sm font-semibold text-foreground">No shared artifacts</div>
          <p className="max-w-sm text-xs text-muted-foreground leading-relaxed">
            Open an HTML or Markdown file and select Share as artifact, or ask your agent to share it.
          </p>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 overflow-hidden">
          <div className="flex w-[320px] shrink-0 flex-col border-r border-border bg-sidebar/60">
            <div className="p-2.5 space-y-2 border-b border-border/70">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
                <Input
                  value={state.search}
                  onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
                  placeholder="Filter artifacts..."
                  className="h-7 pl-7 text-xs"
                />
              </div>
              <div className="flex items-center gap-1 flex-wrap">
                {(['all', 'markdown', 'html', 'report'] as const).map((k) => (
                  <button
                    key={k}
                    type="button"
                    onClick={() => dispatch({ type: 'set_kind_filter', kind: k })}
                    className={cn(
                      'rounded px-2 py-0.5 text-[10.5px] font-medium capitalize cursor-pointer transition-colors',
                      state.kindFilter === k
                        ? 'bg-accent text-foreground'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {k}
                  </button>
                ))}
              </div>
            </div>

            <div className="flex-1 overflow-y-auto p-2 space-y-1">
              {filtered.map((art) => {
                const selected = active?.id === art.id;
                return (
                  <button
                    key={art.id}
                    type="button"
                    onClick={() => dispatch({ type: 'select', id: art.id })}
                    className={cn(
                      'w-full rounded-lg p-2.5 text-left transition-colors cursor-pointer space-y-1',
                      selected
                        ? 'bg-accent text-foreground ring-1 ring-primary/35'
                        : 'hover:bg-accent/45 text-foreground/85',
                    )}
                  >
                    <div className="flex items-center gap-1.5">
                      {art.kind === 'html' ? (
                        <FileCode2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                      ) : (
                        <FileText className="h-3.5 w-3.5 shrink-0 text-violet-400" />
                      )}
                      <span className="truncate text-xs font-semibold">{art.title}</span>
                    </div>
                    <div className="flex items-center justify-between text-[10.5px] text-muted-foreground font-mono">
                      <span className="truncate">{art.fileName}</span>
                      <span>{art.updatedAt}</span>
                    </div>
                    <div className="flex items-center gap-1.5 pt-0.5">
                      <Badge variant="outline" className="text-[9.5px] font-mono">
                        {art.author}
                      </Badge>
                      <Badge variant="secondary" className="text-[9.5px]">
                        {art.sizeLabel}
                      </Badge>
                    </div>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-background">
            {active ? (
              <>
                <div className="flex items-center justify-between border-b border-border/80 bg-panel/45 px-4 py-2">
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-foreground truncate">{active.title}</div>
                    <div className="font-mono text-[10.5px] text-muted-foreground">
                      {active.projectName} · {active.fileName} · {active.author}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <Button size="sm" variant="outline">
                      <Copy className="h-3 w-3" />
                      <span>Copy link</span>
                    </Button>
                    <Button size="sm" variant="secondary">
                      <Share2 className="h-3 w-3" />
                      <span>Shared</span>
                    </Button>
                  </div>
                </div>
                <div className="flex-1 overflow-y-auto p-6">
                  <div className="mx-auto max-w-2xl rounded-xl border border-border bg-card p-5 font-mono text-xs leading-relaxed whitespace-pre-wrap text-foreground/95">
                    {active.content}
                  </div>
                </div>
              </>
            ) : null}
          </div>
        </div>
      )}
    </div>
  );
}
