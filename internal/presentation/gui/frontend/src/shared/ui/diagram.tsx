import { useCallback, useEffect, useId, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import { KeyRound, Link2, Maximize, ZoomIn, ZoomOut } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';
import { Button } from './button';
import {
  FIELD_HEIGHT,
  HEADER_HEIGHT,
  layoutDiagram,
  linkLine,
  type DiagramLink,
  type DiagramTable,
  type LaidTable,
} from './diagram-layout';
import { fitView, keptInSight, scrollView, zoomView, type Size, type View } from './diagram-view';
import { EmptyState } from './empty-state';

export type { DiagramLink, DiagramTable } from './diagram-layout';

export interface DiagramProps {
  tables: DiagramTable[];
  links?: DiagramLink[];
  selected?: string;
  onSelect?: (id: string) => void;
  /** Double click, or Enter on the box. */
  onOpen?: (id: string) => void;
  height?: number;
  locale?: Locale;
  'aria-label': string;
  className?: string;
}

const NO_LINKS: DiagramLink[] = [];
const ZOOM_STEP = 1.25;
const PAN_STEP = 60;
/** A pointer that moved less than this clicked, and did not drag. */
const DRAG_FROM = 4;

type Points = Map<number, { x: number; y: number }>;
type Gesture =
  | { kind: 'pan'; from: { x: number; y: number }; view: View }
  | { kind: 'box'; id: string; from: { x: number; y: number }; box: { x: number; y: number }; moved: boolean }
  | { kind: 'pinch'; distance: number };

function pinchOf(points: Points): { distance: number; middle: { x: number; y: number } } {
  const [a, b] = [...points.values()];
  return { distance: Math.hypot(a.x - b.x, a.y - b.y) || 1, middle: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 } };
}

/** An entity diagram: boxes with fields, and lines from field to field. */
export function Diagram({
  tables,
  links = NO_LINKS,
  selected,
  onSelect,
  onOpen,
  height = 420,
  locale = 'en',
  className,
  'aria-label': label,
}: DiagramProps) {
  const layout = useMemo(() => layoutDiagram(tables, links), [tables, links]);
  const [moved, setMoved] = useState<ReadonlyMap<string, { x: number; y: number }>>(new Map());
  const boxes = useMemo(
    () => new Map(layout.tables.map((table) => [table.id, { ...table, ...moved.get(table.id) }])),
    [layout, moved],
  );
  const [view, setView] = useState<View>({ x: 0, y: 0, scale: 1 });
  const element = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<Size>({ width: 0, height: 0 });
  const id = useId();

  useEffect(() => {
    const box = element.current;
    if (!box) return;
    const measure = () => setSize({ width: box.clientWidth, height: box.clientHeight });
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    return () => observer.disconnect();
  }, []);

  const fit = useCallback(() => setView(fitView(layout, size)), [layout, size]);
  // Fits when it is first seen, and again for other tables, but not when only their contents change.
  const ids = layout.tables.map((table) => table.id).join('\n');
  const fitted = useRef<string | null>(null);
  useEffect(() => {
    if (!size.width || !size.height || fitted.current === ids) return;
    fitted.current = ids;
    fit();
  }, [ids, size, fit]);

  const latest = useRef({ layout, size, view });
  latest.current = { layout, size, view };

  const pointOf = (event: { clientX: number; clientY: number }) => {
    const rect = element.current!.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  };
  const zoom = (factor: number, at = { x: size.width / 2, y: size.height / 2 }) =>
    setView((current) => zoomView(current, factor, at));

  // React listens to the wheel passively, and this has to stop the window from zooming.
  useEffect(() => {
    const box = element.current;
    if (!box) return;
    const onWheel = (event: WheelEvent) => {
      const { layout: content, size: room } = latest.current;
      const unit = event.deltaMode === 1 ? 16 : 1;
      if (event.ctrlKey || event.metaKey) {
        event.preventDefault();
        const at = pointOf(event);
        setView((current) => zoomView(current, Math.exp(-event.deltaY * unit * 0.005), at));
        return;
      }
      // Decided now: it is too late to stop the scrolling of the page when React gets to it.
      const now = latest.current.view;
      const next = scrollView(now, event.deltaX * unit, event.deltaY * unit, content, room);
      if (next.x === now.x && next.y === now.y) return;
      event.preventDefault();
      latest.current.view = next;
      setView(next);
    };
    // Safari, and so the window on macOS, tells about a pinch on a trackpad only like this.
    let scale = 1;
    const onGesture = (event: Event) => {
      event.preventDefault();
      const gesture = event as Event & { scale: number; clientX: number; clientY: number };
      const factor = event.type === 'gesturestart' ? 1 : gesture.scale / scale;
      scale = event.type === 'gesturestart' ? 1 : gesture.scale;
      const at = pointOf(gesture);
      setView((current) => zoomView(current, factor, at));
    };
    box.addEventListener('wheel', onWheel, { passive: false });
    box.addEventListener('gesturestart', onGesture);
    box.addEventListener('gesturechange', onGesture);
    return () => {
      box.removeEventListener('wheel', onWheel);
      box.removeEventListener('gesturestart', onGesture);
      box.removeEventListener('gesturechange', onGesture);
    };
  }, []);

  const pointers = useRef<Points>(new Map());
  const gesture = useRef<Gesture | null>(null);
  const dragged = useRef(false);

  const onPointerDown = (event: PointerEvent) => {
    if (event.button !== 0 || (event.target as Element).closest('[data-controls]')) return;
    pointers.current.set(event.pointerId, pointOf(event));
    if (pointers.current.size === 2) {
      gesture.current = { kind: 'pinch', distance: pinchOf(pointers.current).distance };
      return;
    }
    dragged.current = false;
    const tableId = (event.target as Element).closest<HTMLElement>('[data-table]')?.dataset.table;
    const box = tableId === undefined ? undefined : boxes.get(tableId);
    gesture.current = box
      ? { kind: 'box', id: box.id, from: pointOf(event), box: { x: box.x, y: box.y }, moved: false }
      : { kind: 'pan', from: pointOf(event), view };
  };

  const onPointerMove = (event: PointerEvent) => {
    const now = gesture.current;
    if (!now || !pointers.current.has(event.pointerId)) return;
    const point = pointOf(event);
    pointers.current.set(event.pointerId, point);
    if (now.kind === 'pinch') {
      if (pointers.current.size < 2) return;
      const { distance, middle } = pinchOf(pointers.current);
      zoom(distance / now.distance, middle);
      now.distance = distance;
      return;
    }
    const dx = point.x - now.from.x;
    const dy = point.y - now.from.y;
    if (!dragged.current && Math.hypot(dx, dy) < DRAG_FROM) return;
    // Only now, or a plain click would go to the whole diagram and not to the box.
    if (!dragged.current) element.current?.setPointerCapture?.(event.pointerId);
    dragged.current = true;
    if (now.kind === 'pan') {
      setView(keptInSight({ ...now.view, x: now.view.x + dx, y: now.view.y + dy }, layout, size));
    } else {
      const at = { x: now.box.x + dx / view.scale, y: now.box.y + dy / view.scale };
      setMoved((current) => new Map(current).set(now.id, at));
    }
  };

  const onPointerEnd = (event: PointerEvent) => {
    pointers.current.delete(event.pointerId);
    if (pointers.current.size === 0) gesture.current = null;
  };

  /** Brings a box into sight when the keyboard goes to it. */
  const reveal = (box: LaidTable) => {
    if (!size.width || gesture.current) return;
    setView((current) => {
      const shift = (at: number, start: number, length: number, room: number) => {
        const from = at + start * current.scale;
        if (from < 0 || length * current.scale > room) return at - from + 16;
        const over = from + length * current.scale - room;
        return over > 0 ? at - over - 16 : at;
      };
      return {
        scale: current.scale,
        x: shift(current.x, box.x, box.width, size.width),
        y: shift(current.y, box.y, box.height, size.height),
      };
    });
  };

  const onKeyDown = (event: KeyboardEvent) => {
    if (event.metaKey || event.ctrlKey || event.altKey) return;
    const pan = (x: number, y: number) =>
      setView((current) => keptInSight({ ...current, x: current.x + x, y: current.y + y }, layout, size));
    if (event.key === '+' || event.key === '=') zoom(ZOOM_STEP);
    else if (event.key === '-') zoom(1 / ZOOM_STEP);
    else if (event.key === '0') fit();
    else if (event.key === 'ArrowLeft') pan(PAN_STEP, 0);
    else if (event.key === 'ArrowRight') pan(-PAN_STEP, 0);
    else if (event.key === 'ArrowUp') pan(0, PAN_STEP);
    else if (event.key === 'ArrowDown') pan(0, -PAN_STEP);
    else return;
    event.preventDefault();
  };

  const act = useRef({ onSelect, onOpen, reveal });
  act.current = { onSelect, onOpen, reveal };
  // Not drawn anew while the view only moves: with many tables that is too slow for each step of a pointer.
  const content = useMemo(() => {
    const right = Math.max(layout.width, ...[...boxes.values()].map((box) => box.x + box.width));
    const bottom = Math.max(layout.height, ...[...boxes.values()].map((box) => box.y + box.height));
    return (
      <>
        <svg aria-hidden width={right} height={bottom} className="pointer-events-none absolute top-0 left-0 overflow-visible">
          {layout.links.map((link, at) => {
            const from = boxes.get(link.from.table)!;
            const to = boxes.get(link.to.table)!;
            const active = selected !== undefined && (from.id === selected || to.id === selected);
            const { path, start, end } = linkLine(from, link.from.field, to, link.to.field);
            return (
              <g
                key={at}
                data-link={`${from.id}.${link.from.field}>${to.id}.${link.to.field}`}
                className={active ? 'text-primary' : 'text-muted-foreground/60'}
              >
                <path d={path} fill="none" stroke="currentColor" strokeWidth={active ? 2 : 1.25} vectorEffect="non-scaling-stroke" />
                <circle cx={start.x} cy={start.y} r={2.5} fill="currentColor" />
                <circle cx={end.x} cy={end.y} r={3.5} fill="var(--background)" stroke="currentColor" strokeWidth={1.5} />
              </g>
            );
          })}
        </svg>
        {[...boxes.values()].map((box, at) => (
          <div
            key={box.id}
            data-table={box.id}
            role="button"
            tabIndex={0}
            aria-pressed={selected === box.id}
            aria-label={box.group ? `${box.title} (${box.group})` : box.title}
            aria-describedby={`${id}-${at}`}
            onFocus={(event) => event.currentTarget.matches(':focus-visible') && act.current.reveal(box)}
            onClick={() => !dragged.current && act.current.onSelect?.(box.id)}
            onDoubleClick={() => act.current.onOpen?.(box.id)}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' && event.key !== ' ') return;
              event.preventDefault();
              event.stopPropagation();
              if (event.key === 'Enter' && act.current.onOpen) act.current.onOpen(box.id);
              else act.current.onSelect?.(box.id);
            }}
            style={{ left: box.x, top: box.y, width: box.width, height: box.height }}
            className={cn(
              'absolute cursor-pointer overflow-hidden rounded-md border border-border bg-card text-card-foreground shadow-sm hover:border-muted-foreground/50 focus-visible:outline-2 focus-visible:outline-ring',
              selected === box.id && 'border-primary ring-2 ring-primary/50 hover:border-primary',
            )}
          >
            <div
              className="flex items-center gap-2 border-b border-border bg-muted px-2.5 text-[12px] font-semibold"
              style={{ height: HEADER_HEIGHT }}
            >
              <span className="min-w-0 flex-1 truncate" title={box.title}>
                {box.title}
              </span>
              {box.group && (
                <span className="max-w-[45%] truncate text-[10px] font-normal text-muted-foreground">{box.group}</span>
              )}
            </div>
            <div id={`${id}-${at}`}>
              {box.shown.map((field, row) => (
                <div
                  key={row}
                  className="flex items-center gap-1.5 px-2.5 font-mono text-[11px]"
                  style={{ height: FIELD_HEIGHT }}
                >
                  <span className="flex w-3 shrink-0 justify-center">
                    {field.key === 'primary' && <KeyRound aria-hidden className="h-3 w-3 text-warning" />}
                    {field.key === 'foreign' && <Link2 aria-hidden className="h-3 w-3 text-primary" />}
                    {field.key && <span className="sr-only">{t(locale, `ui.diagram.key.${field.key}`)}</span>}
                  </span>
                  <span className={cn('min-w-0 flex-1 truncate', field.key === 'primary' && 'font-semibold')} title={field.name}>
                    {field.name}
                  </span>
                  {field.type && <span className="max-w-[45%] truncate text-muted-foreground">{field.type}</span>}
                </div>
              ))}
              {box.more > 0 && (
                <div className="px-2.5 text-[11px] text-muted-foreground italic" style={{ height: FIELD_HEIGHT }}>
                  {t(locale, 'ui.diagram.moreFields', { count: box.more })}
                </div>
              )}
            </div>
          </div>
        ))}
      </>
    );
  }, [layout, boxes, selected, locale, id]);

  return (
    <div
      ref={element}
      role="group"
      aria-label={label}
      tabIndex={0}
      onKeyDown={onKeyDown}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerEnd}
      onPointerCancel={onPointerEnd}
      // Focusing a box must move the view, not scroll this element.
      onScroll={(event) => event.currentTarget.scrollTo?.(0, 0)}
      style={{ height }}
      className={cn(
        'relative w-full min-w-0 cursor-grab touch-none overflow-hidden rounded-md border border-border bg-background select-none focus-visible:outline-1 focus-visible:outline-ring active:cursor-grabbing',
        className,
      )}
    >
      {layout.tables.length === 0 && <EmptyState className="h-full text-xs">{t(locale, 'ui.diagram.empty')}</EmptyState>}
      <div
        data-testid="diagram-content"
        className="absolute top-0 left-0 origin-top-left"
        style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})` }}
      >
        {content}
      </div>
      {layout.more > 0 && (
        <p className="absolute bottom-2 left-2 rounded-md border border-border bg-popover px-2 py-1 text-[11px] text-muted-foreground">
          {t(locale, 'ui.diagram.moreTables', { count: layout.more })}
        </p>
      )}
      <div data-controls className="absolute top-2 right-2 flex gap-0.5 rounded-md border border-border bg-popover p-0.5 shadow-md">
        {(
          [
            ['ui.diagram.zoomIn', ZoomIn, () => zoom(ZOOM_STEP)],
            ['ui.diagram.zoomOut', ZoomOut, () => zoom(1 / ZOOM_STEP)],
            ['ui.diagram.fit', Maximize, fit],
          ] as const
        ).map(([key, Icon, act]) => (
          <Button
            key={key}
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t(locale, key)}
            title={t(locale, key)}
            onClick={act}
          >
            <Icon className="h-3.5 w-3.5" />
          </Button>
        ))}
      </div>
    </div>
  );
}
