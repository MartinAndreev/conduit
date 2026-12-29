import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { DaemonTransport } from '@/shared/api/http';
import type { Locale, PluginRuntimeSnapshotDTO, PluginTabId } from '@/shared/api/types';
import { findPluginTab, isUsable, type PluginTab } from '../model/contributedPanels';
import { NO_OPEN_PANELS, openPanelKey, updateOpenPanels, type OpenPanel } from '../model/openPanels';
import { PluginPanelHost } from './PluginPanelHost';

export interface PluginWorkbenchContext {
  plugins: PluginRuntimeSnapshotDTO[];
  transport: DaemonTransport | null;
  locale: Locale;
  projectId?: string;
  worktreeId?: string;
  onOpenSettings?: () => void;
  /** Puts the text in the message box. `visible` is false when the panel is hidden behind another tab. */
  onCompose?: (text: string, visible: boolean) => void;
}

export interface PluginWorkbenchProps extends PluginWorkbenchContext {
  /** How many panels keep running, together with the shown ones. */
  maxOpen: number;
  children: ReactNode;
}

type ShowPanel = (tabId: PluginTabId, element: HTMLElement) => () => void;

const WorkbenchContext = createContext<PluginWorkbenchContext>({ plugins: [], transport: null, locale: 'en' });
const ShowPanelContext = createContext<ShowPanel | null>(null);

export function usePluginWorkbench(): PluginWorkbenchContext {
  return useContext(WorkbenchContext);
}

/**
 * Keeps the panels of the plugins running while they are hidden. They live in one layer over the app and are placed
 * over the slot that shows them, because an iframe loads again from the start when its element gets another parent.
 */
export function PluginWorkbench({
  plugins,
  transport,
  locale,
  projectId,
  worktreeId,
  onOpenSettings,
  onCompose,
  maxOpen,
  children,
}: PluginWorkbenchProps) {
  const [slots, setSlots] = useState<Array<{ tabId: PluginTabId; element: HTMLElement }>>([]);
  const show = useCallback<ShowPanel>((tabId, element) => {
    const slot = { tabId, element };
    setSlots((current) => [...current, slot]);
    return () => setSlots((current) => current.filter((item) => item !== slot));
  }, []);

  const elements = new Map(slots.map((slot) => [openPanelKey(slot.tabId, projectId, worktreeId), slot.element]));
  const shown = slots.map(
    ({ tabId }): OpenPanel => ({ key: openPanelKey(tabId, projectId, worktreeId), tabId, projectId, worktreeId }),
  );
  const [open, setOpen] = useState(NO_OPEN_PANELS);
  const nextOpen = updateOpenPanels(open, shown, maxOpen, (tabId) => {
    const tab = findPluginTab(plugins, tabId);
    return Boolean(tab && isUsable(tab.plugin));
  });
  if (nextOpen !== open) setOpen(nextOpen);

  const context = useMemo(
    () => ({ plugins, transport, locale, projectId, worktreeId, onOpenSettings, onCompose }),
    [plugins, transport, locale, projectId, worktreeId, onOpenSettings, onCompose],
  );

  return (
    <WorkbenchContext.Provider value={context}>
      <ShowPanelContext.Provider value={show}>
        {children}
        {nextOpen.panels.map((panel) => {
          const tab = findPluginTab(plugins, panel.tabId);
          return tab && <LayerPanel key={panel.key} panel={panel} tab={tab} slot={elements.get(panel.key) ?? null} />;
        })}
      </ShowPanelContext.Provider>
    </WorkbenchContext.Provider>
  );
}

/** The place where a panel is shown, for as long as this is mounted. */
export function PluginPanelSlot({ tabId }: { tabId: PluginTabId }) {
  const show = useContext(ShowPanelContext);
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => (ref.current ? show?.(tabId, ref.current) : undefined), [show, tabId]);
  return <div ref={ref} data-plugin-slot={tabId} className="h-full w-full min-w-0" />;
}

function LayerPanel({ panel, tab, slot }: { panel: OpenPanel; tab: PluginTab; slot: HTMLElement | null }) {
  const { transport, locale, onOpenSettings, onCompose } = usePluginWorkbench();
  const place = usePlace(slot);
  const visible = slot !== null;
  return (
    <div
      className="fixed z-0"
      style={{
        ...place,
        // A page of a plugin should not go on drawing when nobody sees it. The other kind keeps its scroll positions.
        ...(visible ? {} : tab.panel.kind === 'html' ? { display: 'none' } : { visibility: 'hidden' }),
      }}
    >
      <PluginPanelHost
        transport={transport}
        plugin={tab.plugin}
        target={{ kind: 'panel', id: tab.panel.id, title: tab.panel.title }}
        projectId={panel.projectId}
        worktreeId={panel.worktreeId}
        locale={locale}
        visible={visible}
        onCompose={onCompose}
        onOpenSettings={onOpenSettings}
      />
    </div>
  );
}

interface Place {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** Where the element is on the screen, or where it was last. */
function usePlace(element: HTMLElement | null): Place {
  const [place, setPlace] = useState<Place>({ left: 0, top: 0, width: 0, height: 0 });
  const measure = useCallback(() => {
    if (!element) return;
    const { left, top, width, height } = element.getBoundingClientRect();
    setPlace((last) =>
      last.left === left && last.top === top && last.width === width && last.height === height
        ? last
        : { left, top, width, height },
    );
  }, [element]);

  // The slot can move without a change of its size, so it is measured after every change in the app shell too.
  useLayoutEffect(measure);
  useLayoutEffect(() => {
    if (!element) return;
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
    observer?.observe(element);
    window.addEventListener('resize', measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener('resize', measure);
    };
  }, [element, measure]);
  return place;
}
