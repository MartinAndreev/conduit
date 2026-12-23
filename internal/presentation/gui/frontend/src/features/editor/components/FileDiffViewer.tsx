import { useMemo, useState } from 'react';
import { Columns2, FileCode2, GitCompare, Rows2, WrapText } from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { highlightFileLines, highlightSingleLine } from '@/shared/lib/highlight';
import { cn } from '@/shared/lib/utils';
import type { DiffLineDTO, FileContentDTO, FileDiffDTO } from '@/shared/api/types';

export interface FileDiffViewerProps {
  mode: 'file' | 'diff';
  onChangeMode?: (mode: 'file' | 'diff') => void;
  file: FileContentDTO | null;
  diff: FileDiffDTO | null;
  loading?: boolean;
}

export function FileDiffViewer({ mode, onChangeMode, file, diff, loading = false }: FileDiffViewerProps) {
  const [diffLayout, setDiffLayout] = useState<'inline' | 'split'>('inline');
  const [wordWrap, setWordWrap] = useState(true);
  const activePath = mode === 'diff' ? diff?.path ?? file?.path : file?.path ?? diff?.path;

  const highlightedFileLines = useMemo(() => {
    if (!file || file.preview !== 'text') return [];
    return highlightFileLines(file.content ?? '', file.language);
  }, [file]);

  return (
    <div className="flex h-full min-h-0 flex-col bg-background">
      {/* File / Diff Header */}
      <div className="flex items-center justify-between gap-2 border-b border-border/80 bg-panel/50 px-3 py-1.5">
        <div className="flex items-center gap-2 min-w-0">
          {mode === 'diff' ? (
            <GitCompare className="h-3.5 w-3.5 shrink-0 text-amber-400" />
          ) : (
            <FileCode2 className="h-3.5 w-3.5 shrink-0 text-sky-400" />
          )}
          <span className="truncate font-mono text-[11.5px] text-foreground/95">
            {activePath || 'Select a file or change from Inspector'}
          </span>
          {(file || diff) && (
            <button
              type="button"
              title={wordWrap ? 'Disable word wrap' : 'Enable word wrap'}
              aria-label="Toggle word wrap"
              aria-pressed={wordWrap}
              onClick={() => setWordWrap((v) => !v)}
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
          )}

          {mode === 'diff' && diff && (
            <div className="flex items-center gap-1 shrink-0 font-mono text-[10px]">
              <Badge variant="success">+{diff.additions}</Badge>
              <Badge variant="destructive">-{diff.deletions}</Badge>
            </div>
          )}
          {mode === 'file' && file && (
            <Badge variant="secondary" className="shrink-0 font-mono text-[10px]">
              {file.language} · {file.line_count}L
            </Badge>
          )}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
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

          {(file || diff) && (
            <button
              type="button"
              title={wordWrap ? 'Disable word wrap' : 'Enable word wrap'}
              aria-label="Toggle word wrap"
              aria-pressed={wordWrap}
              onClick={() => setWordWrap((v) => !v)}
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
          )}

          {mode === 'diff' && diff && (
            <div className="inline-flex rounded border border-border bg-background/70 p-0.5">
              <button
                type="button"
                title="Inline diff"
                onClick={() => setDiffLayout('inline')}
                className={cn(
                  'rounded p-1 cursor-pointer',
                  diffLayout === 'inline' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <Rows2 className="h-3 w-3" />
              </button>
              <button
                type="button"
                title="Side-by-side diff"
                onClick={() => setDiffLayout('split')}
                className={cn(
                  'rounded p-1 cursor-pointer',
                  diffLayout === 'split' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <Columns2 className="h-3 w-3" />
              </button>
            </div>
          )}
        </div>
      </div>

      {/* Viewer Body */}
      <div className="flex-1 overflow-auto font-mono text-[11.5px] leading-[1.6]">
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
                        wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre',
                        line.kind === 'add' && 'bg-emerald-500/12 text-emerald-200',
                        line.kind === 'delete' && 'bg-rose-500/12 text-rose-200',
                        line.kind === 'context' && 'text-foreground/80',
                      )}
                    >
                      <span className="w-10 shrink-0 select-none border-r border-border/40 px-2 text-right text-[10.5px] text-muted-foreground/50">
                        {line.old_line || ''}
                      </span>
                      <span className="w-10 shrink-0 select-none border-r border-border/40 px-2 text-right text-[10.5px] text-muted-foreground/50">
                        {line.new_line || ''}
                      </span>
                      <span className="w-5 shrink-0 select-none text-center opacity-75">
                        {line.kind === 'add' ? '+' : line.kind === 'delete' ? '-' : ' '}
                      </span>
                      <span
                        className="min-w-0 flex-1 pr-4"
                        dangerouslySetInnerHTML={{ __html: highlightSingleLine(line.content, diff.language) }}
                      />
                    </div>
                  ))}
                </div>
              ))}
            </div>
          ) : (
            <SplitDiffTable hunks={diff.hunks} language={diff.language} wordWrap={wordWrap} />
          )
        ) : !file ? (
          <div className="p-8 text-center font-sans text-xs text-muted-foreground">
            Click any file in the <span className="text-foreground">Files</span> inspector to preview it here.
          </div>
        ) : file.preview !== 'text' ? (
          <div className="p-6 font-sans text-xs text-muted-foreground">
            Preview unavailable ({file.preview}): {file.reason}
          </div>
        ) : (
          <div className={cn('py-2', wordWrap ? 'w-full' : 'min-w-max')}>
            {highlightedFileLines.map((lineHTML, idx) => (
              <div
                key={idx}
                className={cn(
                  'flex hover:bg-accent/30',
                  wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre',
                )}
              >
                <span className="w-12 shrink-0 select-none border-r border-border/40 pr-3 text-right text-[10.5px] text-muted-foreground/50">
                  {idx + 1}
                </span>
                <span
                  className="min-w-0 flex-1 pl-3 pr-6 text-foreground/90"
                  dangerouslySetInnerHTML={{ __html: lineHTML || '&nbsp;' }}
                />
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

function SplitDiffTable({
  hunks,
  language,
  wordWrap,
}: {
  hunks: FileDiffDTO['hunks'];
  language?: string;
  wordWrap: boolean;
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
                className={cn(
                  'grid grid-cols-2 divide-x divide-border/50',
                  wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre',
                )}
              >
                <div
                  className={cn(
                    'flex min-w-0',
                    row.left?.kind === 'delete' && 'bg-rose-500/12 text-rose-200',
                    row.left?.kind === 'context' && 'text-foreground/80',
                  )}
                >
                  <span className="w-9 shrink-0 select-none px-1.5 text-right text-[10px] text-muted-foreground/50">
                    {row.left?.old_line || ''}
                  </span>
                  <span
                    className={cn('px-2 min-w-0 flex-1', !wordWrap && 'truncate')}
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
                  <span className="w-9 shrink-0 select-none px-1.5 text-right text-[10px] text-muted-foreground/50">
                    {row.right?.new_line || ''}
                  </span>
                  <span
                    className={cn('px-2 min-w-0 flex-1', !wordWrap && 'truncate')}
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
