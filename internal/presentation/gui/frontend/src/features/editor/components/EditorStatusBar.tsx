import { AlertCircle, AlertTriangle, Cpu, Minus, Plus, Sparkles } from 'lucide-react';
import { HintTooltip } from '@/shared/ui/tooltip';
import { cn } from '@/shared/lib/utils';
import type { DocumentIndentMeta, EditorCursorStats } from '../lib/editorCache';

export interface EditorStatusBarProps {
  cursor: EditorCursorStats;
  indentMeta: DocumentIndentMeta;
  languageLabel?: string;
  fontSize: number;
  formatOnSave: boolean;
  lspAvailable: boolean;
  lspServerName: string;
  errorCount: number;
  warnCount: number;
  onOpenGoToLine: () => void;
  onCycleIndent: () => void;
  onChangeFontSize: (next: number) => void;
  onToggleFormatOnSave: () => void;
  onToggleDiagnostics: () => void;
}

export function EditorStatusBar({
  cursor,
  indentMeta,
  languageLabel,
  fontSize,
  formatOnSave,
  lspAvailable,
  lspServerName,
  errorCount,
  warnCount,
  onOpenGoToLine,
  onCycleIndent,
  onChangeFontSize,
  onToggleFormatOnSave,
  onToggleDiagnostics,
}: EditorStatusBarProps) {
  const indentLabel =
    indentMeta.indentMode === 'tabs' ? `Tabs: ${indentMeta.tabSize}` : `Spaces: ${indentMeta.tabSize}`;

  return (
    <div
      role="status"
      aria-label="Editor status bar"
      className="flex h-6 shrink-0 items-center justify-between gap-2 border-t border-border/80 bg-panel/90 px-2.5 font-mono text-[10.5px] text-muted-foreground select-none"
    >
      {/* Left: LSP & Diagnostics */}
      <div className="flex items-center gap-2 min-w-0">
        {lspAvailable ? (
          <HintTooltip label="Toggle diagnostics drawer">
            <button
              type="button"
              onClick={onToggleDiagnostics}
              className="inline-flex items-center gap-1.5 rounded px-1 py-0.5 hover:bg-accent/60 hover:text-foreground cursor-pointer transition-colors"
            >
              <Cpu className="h-3 w-3 text-emerald-400" />
              <span className="truncate max-w-[120px]">{lspServerName || 'LSP'}</span>
              <span className={cn('inline-flex items-center gap-0.5', errorCount > 0 && 'text-rose-300')}>
                <AlertCircle className="h-2.5 w-2.5" />
                {errorCount}
              </span>
              <span className={cn('inline-flex items-center gap-0.5', warnCount > 0 && 'text-amber-300')}>
                <AlertTriangle className="h-2.5 w-2.5" />
                {warnCount}
              </span>
            </button>
          </HintTooltip>
        ) : (
          <span className="text-[10px] text-muted-foreground/70">Plain editor</span>
        )}
      </div>

      {/* Right: Cursor, Indent, EOL, Format on Save, Font Size, Language */}
      <div className="flex items-center gap-2 shrink-0">
        <HintTooltip label="Go to Line (⌃G)">
          <button
            type="button"
            onClick={onOpenGoToLine}
            className="rounded px-1 py-0.5 hover:bg-accent/60 hover:text-foreground cursor-pointer transition-colors"
          >
            Ln {cursor.line}, Col {cursor.col}
            {cursor.selectedChars > 0 ? ` (${cursor.selectedChars} sel)` : ''}
            {cursor.cursorCount > 1 ? ` · ${cursor.cursorCount} cursors` : ''}
          </button>
        </HintTooltip>

        <HintTooltip label="Click to cycle indentation (Spaces 2 / Spaces 4 / Tabs)">
          <button
            type="button"
            onClick={onCycleIndent}
            className="rounded px-1 py-0.5 hover:bg-accent/60 hover:text-foreground cursor-pointer transition-colors"
          >
            {indentLabel}
          </button>
        </HintTooltip>

        <span className="hidden sm:inline">UTF-8</span>
        <span className="hidden sm:inline">{indentMeta.eol}</span>

        {lspAvailable && (
          <HintTooltip label={formatOnSave ? 'Format on Save: ON (click to disable)' : 'Format on Save: OFF (click to enable)'}>
            <button
              type="button"
              onClick={onToggleFormatOnSave}
              aria-pressed={formatOnSave}
              className={cn(
                'inline-flex items-center gap-1 rounded px-1 py-0.5 cursor-pointer transition-colors',
                formatOnSave
                  ? 'bg-violet-500/20 text-violet-200 hover:bg-violet-500/30'
                  : 'hover:bg-accent/60 hover:text-foreground',
              )}
            >
              <Sparkles className="h-2.5 w-2.5" />
              <span className="hidden md:inline">Fmt on Save</span>
            </button>
          </HintTooltip>
        )}

        <div className="hidden sm:inline-flex items-center gap-0.5 rounded border border-border/60 bg-background/50 px-0.5">
          <HintTooltip label="Decrease font size (⌘-)">
            <button
              type="button"
              aria-label="Decrease font size"
              onClick={() => onChangeFontSize(Math.max(10, fontSize - 1))}
              className="p-0.5 hover:text-foreground cursor-pointer"
            >
              <Minus className="h-2.5 w-2.5" />
            </button>
          </HintTooltip>
          <HintTooltip label="Reset font size (⌘0)">
            <button
              type="button"
              onClick={() => onChangeFontSize(12)}
              className="px-1 text-[10px] hover:text-foreground cursor-pointer"
            >
              {fontSize}px
            </button>
          </HintTooltip>
          <HintTooltip label="Increase font size (⌘+)">
            <button
              type="button"
              aria-label="Increase font size"
              onClick={() => onChangeFontSize(Math.min(22, fontSize + 1))}
              className="p-0.5 hover:text-foreground cursor-pointer"
            >
              <Plus className="h-2.5 w-2.5" />
            </button>
          </HintTooltip>
        </div>

        {languageLabel && <span className="hidden md:inline text-foreground/80">{languageLabel}</span>}
      </div>
    </div>
  );
}
