import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import '@xterm/xterm/css/xterm.css';
import {
  Bot,
  ChevronDown,
  Eraser,
  GitBranch,
  Lock,
  Plus,
  RefreshCw,
  Terminal as TerminalIcon,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import {
  attachTerminalTransport,
  useTerminalTabs,
  type TerminalStreamTransport,
} from '../hooks/useTerminalTabs';
import { cn } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type { TerminalSessionDTO } from '@/shared/api/types';

export interface TerminalPanelProps {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  worktreeId?: string;
  branch?: string;
  rootPath?: string;
  mockTabs?: TerminalSessionDTO[];
}

const TAB_PRESETS = [
  { id: 'shell', label: 'New shell', name: 'shell' },
  { id: 'dev-server', label: 'dev-server', name: 'dev-server' },
  { id: 'tests', label: 'tests', name: 'tests' },
  { id: 'logs', label: 'logs', name: 'logs' },
];

const XTERM_THEME = {
  background: '#0c0e14',
  foreground: '#d7dce8',
  cursor: '#a78bfa',
  cursorAccent: '#0c0e14',
  selectionBackground: 'rgba(139, 92, 246, 0.32)',
  black: '#161925',
  red: '#f87171',
  green: '#34d399',
  yellow: '#fbbf24',
  blue: '#60a5fa',
  magenta: '#c084fc',
  cyan: '#38bdf8',
  white: '#e2e8f0',
  brightBlack: '#64748b',
  brightRed: '#fca5a5',
  brightGreen: '#6ee7b7',
  brightYellow: '#fcd34d',
  brightBlue: '#93c5fd',
  brightMagenta: '#d8b4fe',
  brightCyan: '#7dd3fc',
  brightWhite: '#f8fafc',
};

export function TerminalPanel({
  transport,
  projectId,
  threadId,
  worktreeId,
  branch,
  rootPath,
  mockTabs,
}: TerminalPanelProps) {
  const {
    state,
    dispatch,
    tabs,
    activeTab,
    isCreating,
    handleCreateTab,
    handleCloseTab,
    handleToggleShared,
    handleCommitRename,
  } = useTerminalTabs({
    transport,
    projectId,
    threadId,
    worktreeId,
    mockTabs,
  });

  const presetWrapRef = useRef<HTMLDivElement>(null);
  const presetMenuRef = useRef<HTMLDivElement>(null);
  const [presetCoords, setPresetCoords] = useState<{ left: number; top: number } | null>(null);
  const [reconnectNonce, setReconnectNonce] = useState(0);

  useEffect(() => {
    if (!state.presetMenuOpen) {
      setPresetCoords(null);
      return;
    }
    const rect = presetWrapRef.current?.getBoundingClientRect();
    if (rect) {
      setPresetCoords({ left: Math.max(8, rect.left), top: rect.bottom + 4 });
    }
    const onOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      if (
        presetWrapRef.current?.contains(target) ||
        presetMenuRef.current?.contains(target)
      ) {
        return;
      }
      dispatch({ type: 'toggle_preset_menu' });
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') dispatch({ type: 'toggle_preset_menu' });
    };
    document.addEventListener('mousedown', onOutside);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onOutside);
      document.removeEventListener('keydown', onKey);
    };
  }, [state.presetMenuOpen, dispatch]);

  const hostRef = useRef<HTMLDivElement>(null);
  const xtermRef = useRef<XTerm | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const transportRef = useRef<TerminalStreamTransport | null>(null);

  // Mount xterm.js once per active tab presence and attach ResizeObserver + FitAddon.
  useEffect(() => {
    const host = hostRef.current;
    if (!host || !activeTab) return;

    let term: XTerm | null = null;
    let fit: FitAddon | null = null;
    try {
      term = new XTerm({
        cursorBlink: true,
        fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, Monaco, Consolas, monospace",
        fontSize: 12.5,
        lineHeight: 1.35,
        scrollback: 5000,
        convertEol: false,
        theme: XTERM_THEME,
      });
      fit = new FitAddon();
      term.loadAddon(fit);
      term.loadAddon(new WebLinksAddon());
      term.open(host);
      fit.fit();
      term.focus();
    } catch {
      // jsdom test environments without canvas context skip native xterm mount cleanly.
      return;
    }

    xtermRef.current = term;
    fitRef.current = fit;

    const dataSub = term.onData((chunk) => {
      if (transportRef.current) {
        transportRef.current.write(chunk);
      } else if (!transport) {
        // Storybook / offline interactive preview echo.
        term?.write(chunk === '\r' ? '\r\n$ ' : chunk);
      }
    });

    const resizeSub = term.onResize(({ cols, rows }) => {
      transportRef.current?.resize(cols, rows);
    });

    let observer: ResizeObserver | null = null;
    if (typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(() => {
        try {
          fit?.fit();
        } catch {
          // ignore transient hidden container resize
        }
      });
      observer.observe(host);
    }

    return () => {
      observer?.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      term?.dispose();
      xtermRef.current = null;
      fitRef.current = null;
    };
  }, [activeTab?.id, transport]);

  // Attach live PTY stream whenever the active tab changes.
  useEffect(() => {
    transportRef.current?.close();
    transportRef.current = null;

    if (!activeTab) {
      dispatch({ type: 'set_connection_state', state: 'idle', error: null });
      return;
    }

    if (!transport) {
      dispatch({ type: 'set_connection_state', state: 'live', error: null });
      const banner = `\x1b[38;5;141mconduit\x1b[0m · ${activeTab.name} (${activeTab.cwd})\r\n\x1b[90m$ \x1b[0m`;
      xtermRef.current?.write(banner);
      return;
    }

    const stream = attachTerminalTransport(transport, activeTab.id, {
      onFrame: (frame) => {
        const term = xtermRef.current;
        if (!term) return;
        if (frame.type === 'snapshot') {
          term.reset();
          if (frame.data) term.write(frame.data);
          // Sync actual fitted xterm dimensions to the PTY immediately after attach.
          const dims = fitRef.current?.proposeDimensions();
          if (dims && dims.cols >= 20 && dims.rows >= 5) {
            stream.resize(dims.cols, dims.rows);
          }
        } else if (frame.type === 'output' && frame.data) {
          term.write(frame.data);
        } else if (frame.type === 'exit') {
          term.write(`\r\n\x1b[90m[process exited with code ${frame.exit_code ?? 0}]\x1b[0m\r\n`);
        }
      },
      onState: (next, err) => {
        dispatch({ type: 'set_connection_state', state: next, error: err });
      },
    });
    transportRef.current = stream;

    return () => {
      stream.close();
      if (transportRef.current === stream) {
        transportRef.current = null;
      }
    };
  }, [activeTab?.id, transport, dispatch, reconnectNonce]);

  return (
    <div
      aria-label="Shared Worktree Terminal"
      className="flex h-full min-h-0 flex-col bg-[#0c0e14] text-foreground select-none"
    >
      {/* Multi-tab Terminal Toolbar */}
      <div className="flex h-9 shrink-0 items-center justify-between gap-2 border-b border-border bg-panel/85 px-2">
        <div className="flex items-center gap-1 min-w-0">
          <div className="flex items-center gap-1 min-w-0 overflow-x-auto">
            {tabs.map((tab) => {
            const active = activeTab?.id === tab.id;
            const isRenaming = state.renamingTabId === tab.id;
            return (
              <div
                key={tab.id}
                onClick={() => dispatch({ type: 'select_tab', id: tab.id })}
                onDoubleClick={() => dispatch({ type: 'start_rename', id: tab.id, currentName: tab.name })}
                role="tab"
                aria-selected={active}
                className={cn(
                  'group flex h-7 max-w-[180px] shrink-0 items-center gap-1.5 rounded-md border px-2 text-[11px] transition-colors cursor-pointer',
                  active
                    ? 'border-border bg-[#0c0e14] text-foreground shadow-xs'
                    : 'border-transparent text-muted-foreground hover:bg-accent/50 hover:text-foreground',
                )}
              >
                <span
                  className={cn(
                    'h-1.5 w-1.5 shrink-0 rounded-full',
                    tab.status === 'running' ? 'bg-emerald-400' : 'bg-zinc-500',
                  )}
                />
                {isRenaming ? (
                  <input
                    autoFocus
                    value={state.renameDraft}
                    onChange={(e) => dispatch({ type: 'set_rename_draft', value: e.target.value })}
                    onBlur={handleCommitRename}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') handleCommitRename();
                      if (e.key === 'Escape') dispatch({ type: 'cancel_rename' });
                    }}
                    onClick={(e) => e.stopPropagation()}
                    className="w-24 bg-transparent text-[11px] text-foreground focus:outline-none border-b border-primary"
                  />
                ) : (
                  <span className="truncate font-mono">{tab.name}</span>
                )}
                {tab.shared_with_bots && (
                  <Bot className="h-3 w-3 shrink-0 text-violet-400/80" aria-label="Shared with bots" />
                )}
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    handleCloseTab(tab.id);
                  }}
                  aria-label={`Close terminal ${tab.name}`}
                  className="ml-0.5 rounded p-0.5 text-muted-foreground/70 opacity-70 hover:bg-accent hover:text-foreground hover:opacity-100 cursor-pointer"
                >
                  <X className="h-3 w-3" />
                </button>
              </div>
            );
          })}

          </div>

          {/* Add Tab (+) with Preset Dropdown (outside overflow-x-auto so menu never clips) */}
          <div ref={presetWrapRef} className="relative flex items-center shrink-0">
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  disabled={isCreating}
                  onClick={() => handleCreateTab()}
                  aria-label="New terminal tab"
                  className="flex h-7 w-7 items-center justify-center rounded-l-md border border-border/70 bg-background/60 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer disabled:opacity-50"
                >
                  <Plus className="h-3.5 w-3.5" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom">New shell tab in this worktree</TooltipContent>
            </Tooltip>
            <button
              type="button"
              onClick={() => dispatch({ type: 'toggle_preset_menu' })}
              aria-label="New named terminal preset"
              aria-expanded={state.presetMenuOpen}
              className="flex h-7 w-5 items-center justify-center rounded-r-md border border-l-0 border-border/70 bg-background/60 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
            >
              <ChevronDown className="h-3 w-3" />
            </button>

            {state.presetMenuOpen &&
              presetCoords &&
              createPortal(
                <div
                  ref={presetMenuRef}
                  role="menu"
                  style={{ left: presetCoords.left, top: presetCoords.top }}
                  className="fixed z-50 w-40 rounded-lg border border-border bg-popover py-1 text-popover-foreground shadow-xl text-xs"
                >
                  {TAB_PRESETS.map((preset) => (
                    <button
                      key={preset.id}
                      type="button"
                      role="menuitem"
                      onClick={() => handleCreateTab(preset.name)}
                      className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left font-mono text-[11px] text-foreground/90 hover:bg-accent cursor-pointer"
                    >
                      <TerminalIcon className="h-3 w-3 text-emerald-400" />
                      <span>{preset.label}</span>
                    </button>
                  ))}
                </div>,
                document.body,
              )}
          </div>
        </div>

        {/* Right Controls: Shared Bot Access Toggle, Branch, Clear */}
        <div className="flex items-center gap-1.5 shrink-0">
          {branch && (
            <Badge variant="outline" className="hidden lg:inline-flex font-mono text-[10px] max-w-[160px] truncate">
              <GitBranch className="h-2.5 w-2.5 shrink-0 text-sky-400" />
              <span className="truncate">{branch}</span>
            </Badge>
          )}

          {activeTab && (
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  onClick={() => handleToggleShared(activeTab)}
                  aria-pressed={activeTab.shared_with_bots}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[10.5px] font-medium transition-colors cursor-pointer',
                    activeTab.shared_with_bots
                      ? 'border-violet-500/40 bg-violet-500/15 text-violet-200 hover:bg-violet-500/25'
                      : 'border-border bg-background/60 text-muted-foreground hover:text-foreground',
                  )}
                >
                  {activeTab.shared_with_bots ? (
                    <>
                      <Bot className="h-3 w-3 text-violet-300" />
                      <span className="hidden sm:inline">Shared</span>
                    </>
                  ) : (
                    <>
                      <Lock className="h-3 w-3" />
                      <span className="hidden sm:inline">Private</span>
                    </>
                  )}
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom">
                {activeTab.shared_with_bots
                  ? 'Authorized worktree bots can read output and run commands here via Conduit MCP. Click to lock private.'
                  : 'Private human-only terminal. Bots cannot read or run commands here. Click to share.'}
              </TooltipContent>
            </Tooltip>
          )}

          {activeTab && (
            <Tooltip>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  onClick={() => xtermRef.current?.clear()}
                  aria-label="Clear terminal screen"
                  className="flex h-7 w-7 items-center justify-center rounded-md border border-border/70 bg-background/60 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
                >
                  <Eraser className="h-3.5 w-3.5" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="bottom">Clear screen</TooltipContent>
            </Tooltip>
          )}
        </div>
      </div>

      {/* Active Tab Metadata Sub-strip */}
      {activeTab && (
        <div className="flex h-6 shrink-0 items-center justify-between border-b border-border/50 bg-[#0f1219] px-3 font-mono text-[10px] text-muted-foreground">
          <span className="truncate">
            {activeTab.cwd} · {activeTab.shell.split('/').pop()}
            {activeTab.pid ? ` · pid ${activeTab.pid}` : ''}
          </span>
          <span className="flex items-center gap-2 shrink-0">
            {activeTab.last_actor === 'bot' && activeTab.last_bot_id && (
              <span className="text-violet-300">last: @{activeTab.last_bot_id}</span>
            )}
            <span
              className={cn(
                state.connectionState === 'live' && 'text-emerald-400',
                state.connectionState === 'connecting' && 'text-sky-400',
                state.connectionState === 'disconnected' && 'text-amber-300',
                state.connectionState === 'error' && 'text-rose-400',
              )}
            >
              {state.connectionState}
            </span>
            {(state.connectionState === 'disconnected' || state.connectionState === 'error') && (
              <button
                type="button"
                onClick={() => setReconnectNonce((n) => n + 1)}
                className="inline-flex items-center gap-1 rounded border border-amber-500/40 bg-amber-500/15 px-1.5 py-0.5 text-[9.5px] text-amber-200 hover:bg-amber-500/25 cursor-pointer"
              >
                <RefreshCw className="h-2.5 w-2.5" />
                <span>Reconnect</span>
              </button>
            )}
          </span>
        </div>
      )}

      {/* Terminal Body or Empty State */}
      {activeTab ? (
        <div className="relative min-h-0 flex-1 overflow-hidden p-2">
          {state.errorMessage && (
            <div className="mb-2 rounded-md border border-rose-500/40 bg-rose-500/10 px-2.5 py-1.5 text-[11px] text-rose-200">
              {state.errorMessage}
            </div>
          )}
          <div ref={hostRef} className="h-full w-full" />
        </div>
      ) : (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center">
          <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-emerald-500/30 bg-emerald-500/10 text-emerald-300">
            <TerminalIcon className="h-5 w-5" />
          </div>
          <div className="space-y-1 max-w-sm">
            <div className="text-sm font-semibold text-foreground">Shared Worktree Terminal</div>
            <div className="text-xs text-muted-foreground">
              Open real PTY tabs scoped to{' '}
              <span className="font-mono text-foreground/90">{rootPath || branch || 'this worktree'}</span>.
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-center gap-2">
            <Button size="sm" onClick={() => handleCreateTab('shell')} disabled={isCreating}>
              <Plus className="h-3.5 w-3.5" />
              <span>New Shell</span>
            </Button>
            <Button size="sm" variant="outline" onClick={() => handleCreateTab('dev-server')} disabled={isCreating}>
              <span>dev-server</span>
            </Button>
            <Button size="sm" variant="outline" onClick={() => handleCreateTab('tests')} disabled={isCreating}>
              <span>tests</span>
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
