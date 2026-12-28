import { useEffect, useState } from 'react';
import { AlertCircle, CheckCircle2, Info, X } from 'lucide-react';
import { cn } from '@/shared/lib/utils';

export type ToastVariant = 'error' | 'success' | 'info';

export interface ToastItem {
  id: string;
  title: string;
  description?: string;
  variant: ToastVariant;
  createdAt: number;
}

type Listener = (items: ToastItem[]) => void;

const listeners = new Set<Listener>();
let items: ToastItem[] = [];
let seq = 0;

function emit() {
  const snapshot = [...items];
  for (const fn of listeners) {
    fn(snapshot);
  }
}

export function dismissToast(id: string) {
  const next = items.filter((t) => t.id !== id);
  if (next.length !== items.length) {
    items = next;
    emit();
  }
}

export function clearToasts() {
  if (items.length > 0) {
    items = [];
    emit();
  }
}

export function pushToast(input: {
  title: string;
  description?: string;
  variant?: ToastVariant;
  durationMs?: number;
}): string {
  const title = input.title.trim();
  const description = input.description?.trim() || undefined;
  const variant: ToastVariant = input.variant ?? 'info';
  const now = Date.now();

  // Deduplicate identical messages fired within 2 seconds.
  const duplicate = items.find(
    (t) =>
      t.title === title &&
      t.description === description &&
      t.variant === variant &&
      now - t.createdAt < 2000,
  );
  if (duplicate) return duplicate.id;

  const id = `toast_${++seq}_${now}`;
  const nextItem: ToastItem = { id, title, description, variant, createdAt: now };
  items = [...items.slice(-4), nextItem];
  emit();

  const duration = input.durationMs ?? (variant === 'error' ? 7000 : 4500);
  if (duration > 0 && typeof window !== 'undefined') {
    window.setTimeout(() => dismissToast(id), duration);
  }
  return id;
}

export function pushErrorToast(err: unknown, fallbackTitle = 'Action failed') {
  const rawMessage =
    err instanceof Error
      ? err.message
      : typeof err === 'string'
        ? err
        : 'An unexpected error occurred.';
  const message = rawMessage.trim() || 'An unexpected error occurred.';
  pushToast({
    title: fallbackTitle,
    description: message,
    variant: 'error',
  });
}

export function useToasts(): ToastItem[] {
  const [state, setState] = useState<ToastItem[]>(items);
  useEffect(() => {
    listeners.add(setState);
    setState(items);
    return () => {
      listeners.delete(setState);
    };
  }, []);
  return state;
}

export function ToastViewport() {
  const toasts = useToasts();
  if (toasts.length === 0) return null;

  return (
    <div
      aria-live="polite"
      aria-label="Notifications"
      data-toast-viewport=""
      className="pointer-events-none fixed bottom-4 right-4 z-[90] flex w-full max-w-sm flex-col gap-2 px-3 sm:px-0"
    >
      {toasts.map((t) => (
        <div
          key={t.id}
          role={t.variant === 'error' ? 'alert' : 'status'}
          className={cn(
            'pointer-events-auto flex items-start gap-2.5 rounded-lg border px-3 py-2.5 shadow-xl backdrop-blur-md transition-all',
            t.variant === 'error'
              ? 'border-rose-500/40 bg-zinc-950/95 text-rose-100'
              : t.variant === 'success'
                ? 'border-emerald-500/40 bg-zinc-950/95 text-emerald-100'
                : 'border-border/80 bg-zinc-950/95 text-foreground',
          )}
        >
          {t.variant === 'error' ? (
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
          ) : t.variant === 'success' ? (
            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />
          ) : (
            <Info className="mt-0.5 h-4 w-4 shrink-0 text-sky-400" />
          )}
          <div className="min-w-0 flex-1">
            <div className="text-xs font-medium leading-snug">{t.title}</div>
            {t.description && (
              <div className="mt-0.5 break-words text-[11px] leading-snug text-muted-foreground">
                {t.description}
              </div>
            )}
          </div>
          <button
            type="button"
            onClick={() => dismissToast(t.id)}
            aria-label="Dismiss notification"
            className="rounded p-0.5 text-muted-foreground transition-colors hover:bg-muted/40 hover:text-foreground cursor-pointer"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
}
