import { useEffect, useRef, useState } from 'react';
import { AlertTriangle, Coffee, Monitor } from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import type { AwakeMode, AwakeStatusDTO, UpdateAwakePayload } from '@/shared/api/types';
import { Switch } from '@/shared/ui/switch';
import { cn } from '@/shared/lib/utils';
import { useKeepAwake } from '../hooks/useKeepAwake';

export interface KeepAwakePopoverProps {
  transport?: DaemonTransport | null;
  mockStatus?: AwakeStatusDTO | null;
  initialOpen?: boolean;
  onUpdateOverride?: (payload: UpdateAwakePayload) => void;
}

const MODE_OPTIONS: Array<{ id: AwakeMode; label: string; description: string }> = [
  {
    id: 'on',
    label: 'On',
    description: 'Keep your computer awake continuously until turned off.',
  },
  {
    id: 'agent',
    label: 'Agent',
    description: 'Automatically prevent sleep only while a bot turn or background task is running.',
  },
  {
    id: 'off',
    label: 'Off',
    description: 'Allow your operating system to sleep normally.',
  },
];

export function KeepAwakePopover({
  transport,
  mockStatus,
  initialOpen = false,
  onUpdateOverride,
}: KeepAwakePopoverProps) {
  const [open, setOpen] = useState(initialOpen);
  const containerRef = useRef<HTMLDivElement>(null);
  const { status, isUpdating, update } = useKeepAwake({ transport, mockStatus });

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  const applyUpdate = (payload: UpdateAwakePayload) => {
    if (onUpdateOverride) {
      onUpdateOverride(payload);
      return;
    }
    update(payload);
  };

  const activeModeMeta = MODE_OPTIONS.find((m) => m.id === status.mode) ?? MODE_OPTIONS[2];
  const screenToggleEnabled = status.mode !== 'off';

  return (
    <div ref={containerRef} className="relative flex items-center">
      {/* Status Bar Coffee Cup Trigger */}
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        aria-label={`Keep computer awake: ${status.status_label}`}
        title={`Keep computer awake (${status.status_label})`}
        className={cn(
          'inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-mono text-[10.5px] transition-colors cursor-pointer',
          status.active
            ? 'bg-amber-500/15 text-amber-300 hover:bg-amber-500/25'
            : status.mode === 'agent'
              ? 'text-sky-300/85 hover:bg-accent/60 hover:text-sky-200'
              : open
                ? 'bg-accent text-foreground'
                : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
        )}
      >
        <Coffee className="h-3 w-3" />
        {status.active && <span className="h-1.5 w-1.5 rounded-full bg-amber-300 animate-pulse" />}
      </button>

      {/* Keep Computer Awake Popover */}
      {open && (
        <div
          role="dialog"
          aria-label="Keep computer awake"
          className="absolute bottom-9 right-0 z-50 w-[300px] overflow-hidden rounded-xl border border-border bg-panel/98 text-foreground shadow-2xl backdrop-blur-md"
        >
          {/* Header with Live Status Pill */}
          <div className="flex items-center justify-between border-b border-border/70 px-3.5 py-2.5">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
              <Coffee className={cn('h-3.5 w-3.5', status.active ? 'text-amber-300' : 'text-muted-foreground')} />
              <span>Keep computer awake</span>
            </div>
            <span
              className={cn(
                'rounded-full px-2 py-0.5 font-mono text-[10px] font-medium',
                status.active
                  ? 'bg-amber-500/15 text-amber-300'
                  : status.mode === 'agent'
                    ? 'bg-sky-500/15 text-sky-300'
                    : 'bg-secondary text-muted-foreground',
              )}
            >
              {status.status_label}
            </span>
          </div>

          <div className="p-3.5 space-y-3">
            {/* 3-Way Mode Selector (On / Agent / Off) */}
            <div
              role="radiogroup"
              aria-label="Awake mode"
              className="grid grid-cols-3 gap-1 rounded-lg border border-border/70 bg-background/70 p-0.5"
            >
              {MODE_OPTIONS.map((opt) => {
                const selected = status.mode === opt.id;
                return (
                  <button
                    key={opt.id}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    disabled={isUpdating}
                    onClick={() => applyUpdate({ mode: opt.id })}
                    className={cn(
                      'rounded-md px-2 py-1.5 text-xs font-medium transition-colors cursor-pointer disabled:opacity-50',
                      selected
                        ? opt.id === 'on'
                          ? 'bg-amber-500/20 text-amber-200 shadow-xs'
                          : opt.id === 'agent'
                            ? 'bg-sky-500/20 text-sky-200 shadow-xs'
                            : 'bg-accent text-foreground shadow-xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>

            <p className="text-[11px] leading-relaxed text-muted-foreground">
              {activeModeMeta.description}
            </p>

            {/* Keep the screen on Toggle */}
            <div
              className={cn(
                'flex items-center justify-between gap-3 rounded-lg border border-border/70 bg-background/60 px-3 py-2',
                !screenToggleEnabled && 'opacity-55',
              )}
            >
              <div className="min-w-0">
                <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
                  <Monitor className="h-3.5 w-3.5 text-muted-foreground" />
                  <span>Keep the screen on</span>
                </div>
                <div className="text-[10.5px] text-muted-foreground">
                  Prevent display sleep while awake
                </div>
              </div>
              <Switch
                checked={status.keep_screen_on}
                disabled={!screenToggleEnabled || isUpdating}
                onCheckedChange={(checked) => applyUpdate({ keep_screen_on: checked })}
                aria-label="Keep the screen on"
              />
            </div>

            {/* Unsupported / Error notice */}
            {(!status.supported || status.error) && (
              <div className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-2 text-[11px] text-amber-200">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5" />
                <span>{status.error || `Sleep inhibitor (${status.backend}) is unavailable on this host.`}</span>
              </div>
            )}
          </div>

          {/* Footer metadata */}
          <div className="flex items-center justify-between border-t border-border/70 bg-background/40 px-3.5 py-2 font-mono text-[10px] text-muted-foreground">
            <span>
              {status.mode === 'agent'
                ? status.active_work_count > 0
                  ? `${status.active_work_count} active task${status.active_work_count === 1 ? '' : 's'}`
                  : 'Waiting for agent activity'
                : status.active
                  ? 'System sleep prevented'
                  : 'Normal sleep policy'}
            </span>
            <span>{status.backend}</span>
          </div>
        </div>
      )}
    </div>
  );
}
