import { useEffect, useRef, useState } from 'react';
import {
  Bell,
  BookOpen,
  CalendarClock,
  Columns3,
  ExternalLink,
  Files,
  FolderKanban,
  Globe,
  KeyRound,
  Keyboard,
  MoreHorizontal,
  RefreshCw,
  Settings,
} from 'lucide-react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';
import { cn } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import type { Locale, RailSection, SettingsSectionId, WSConnectionState } from '@/shared/api/types';

export interface ActivityRailProps {
  activeSection: RailSection;
  onSelectSection: (section: RailSection) => void;
  onOpenSettingsSection?: (section: SettingsSectionId) => void;
  onReconnectWS?: () => void;
  unreadNotifications: number;
  pendingApprovals: number;
  wsState: WSConnectionState;
  locale: Locale;
}

const topItems: Array<{ id: RailSection; labelKey: string; icon: typeof FolderKanban }> = [
  { id: 'workspace', labelKey: 'rail.workspace', icon: FolderKanban },
  { id: 'notifications', labelKey: 'rail.notifications', icon: Bell },
  { id: 'kanban', labelKey: 'rail.kanban', icon: Columns3 },
  { id: 'automations', labelKey: 'rail.automations', icon: CalendarClock },
  { id: 'artifacts', labelKey: 'rail.artifacts', icon: Files },
  { id: 'skills', labelKey: 'rail.skills', icon: BookOpen },
];

const bottomItems: Array<{ id: RailSection; labelKey: string; icon: typeof Globe }> = [
  { id: 'remote', labelKey: 'rail.remote', icon: Globe },
  { id: 'settings', labelKey: 'rail.settings', icon: Settings },
];

export function ActivityRail({
  activeSection,
  onSelectSection,
  onOpenSettingsSection,
  onReconnectWS,
  unreadNotifications,
  pendingApprovals,
  wsState,
  locale,
}: ActivityRailProps) {
  const alertCount = pendingApprovals + unreadNotifications;
  const [menuOpen, setMenuOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!menuOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMenuOpen(false);
    };
    window.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [menuOpen]);

  return (
    <nav
      aria-label="Activity Rail"
      className="flex h-full w-[44px] shrink-0 flex-col items-center justify-between border-r border-border bg-rail py-2.5 select-none"
    >
      <div className="flex flex-col items-center gap-1.5">
        {/* Conduit Brand Mark */}
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={() => onSelectSection('workspace')}
              className="mb-2 flex h-7 w-7 items-center justify-center rounded-lg bg-primary/15 text-violet-300 ring-1 ring-primary/30 hover:bg-primary/25 transition-colors cursor-pointer"
              aria-label="Conduit"
            >
              <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2.2">
                <path d="M4 12a8 8 0 0 1 13.66-5.66" strokeLinecap="round" />
                <path d="M20 12a8 8 0 0 1-13.66 5.66" strokeLinecap="round" />
                <circle cx="12" cy="12" r="2.2" fill="currentColor" />
              </svg>
            </button>
          </TooltipTrigger>
          <TooltipContent side="right">Conduit v2 Workbench</TooltipContent>
        </Tooltip>

        {topItems.map(({ id, labelKey, icon: Icon }) => {
          const active = activeSection === id;
          const showBadge = id === 'notifications' && alertCount > 0;
          return (
            <Tooltip key={id}>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  onClick={() => onSelectSection(id)}
                  aria-label={t(locale, labelKey)}
                  aria-current={active ? 'page' : undefined}
                  className={cn(
                    'relative flex h-8 w-8 items-center justify-center rounded-md transition-colors cursor-pointer',
                    active
                      ? 'bg-accent text-foreground shadow-xs before:absolute before:-left-[6px] before:h-4 before:w-[2px] before:rounded-r before:bg-primary'
                      : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                  )}
                >
                  <Icon className="h-[16px] w-[16px]" />
                  {showBadge && (
                    <span
                      className={cn(
                        'absolute -right-0.5 -top-0.5 flex h-3.5 min-w-[14px] items-center justify-center rounded-full px-1 text-[9px] font-semibold leading-none text-white',
                        pendingApprovals > 0 ? 'bg-amber-500' : 'bg-primary',
                      )}
                    >
                      {alertCount > 9 ? '9+' : alertCount}
                    </span>
                  )}
                </button>
              </TooltipTrigger>
              <TooltipContent side="right">{t(locale, labelKey)}</TooltipContent>
            </Tooltip>
          );
        })}
      </div>

      <div className="flex flex-col items-center gap-1.5">
        {/* Live WS health dot */}
        <Tooltip>
          <TooltipTrigger asChild>
            <div className="mb-1 flex h-5 w-5 items-center justify-center" aria-label={`Daemon ${wsState}`}>
              <span
                className={cn(
                  'h-2 w-2 rounded-full',
                  wsState === 'connected' && 'bg-emerald-400 shadow-[0_0_6px_rgba(52,211,153,0.7)]',
                  wsState === 'reconnecting' && 'bg-amber-400 animate-pulse',
                  wsState === 'connecting' && 'bg-sky-400 animate-pulse',
                  wsState === 'disconnected' && 'bg-rose-500',
                )}
              />
            </div>
          </TooltipTrigger>
          <TooltipContent side="right">
            Daemon: {t(locale, `ws.${wsState}`)}
          </TooltipContent>
        </Tooltip>

        {bottomItems.map(({ id, labelKey, icon: Icon }) => {
          const active = activeSection === id;
          return (
            <Tooltip key={id}>
              <TooltipTrigger asChild>
                <button
                  type="button"
                  onClick={() => onSelectSection(id)}
                  aria-label={t(locale, labelKey)}
                  aria-current={active ? 'page' : undefined}
                  className={cn(
                    'relative flex h-8 w-8 items-center justify-center rounded-md transition-colors cursor-pointer',
                    active
                      ? 'bg-accent text-foreground shadow-xs before:absolute before:-left-[6px] before:h-4 before:w-[2px] before:rounded-r before:bg-primary'
                      : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                  )}
                >
                  <Icon className="h-[16px] w-[16px]" />
                </button>
              </TooltipTrigger>
              <TooltipContent side="right">{t(locale, labelKey)}</TooltipContent>
            </Tooltip>
          );
        })}

        {/* Local-first Conduit Utility Menu (Orca bottom-left popover equivalent) */}
        <div ref={menuRef} className="relative">
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                onClick={() => setMenuOpen((o) => !o)}
                aria-label="Conduit menu"
                aria-expanded={menuOpen}
                className={cn(
                  'flex h-8 w-8 items-center justify-center rounded-md transition-colors cursor-pointer',
                  menuOpen
                    ? 'bg-accent text-foreground'
                    : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                )}
              >
                <MoreHorizontal className="h-4 w-4" />
              </button>
            </TooltipTrigger>
            <TooltipContent side="right">Conduit Menu</TooltipContent>
          </Tooltip>

          {menuOpen && (
            <div
              role="menu"
              aria-label="Conduit quick menu"
              className="absolute bottom-0 left-11 z-50 w-56 rounded-xl border border-border bg-panel/98 py-1.5 shadow-2xl backdrop-blur-md text-xs"
            >
              <div className="px-3 py-1.5 border-b border-border/70">
                <div className="font-semibold text-foreground">Conduit v2</div>
                <div className="text-[10.5px] text-muted-foreground">Local-first Multi-Agent Workbench</div>
              </div>

              <div className="py-1">
                <button
                  type="button"
                  role="menuitem"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenSettingsSection ? onOpenSettingsSection('general') : onSelectSection('settings');
                  }}
                  className="flex w-full items-center justify-between px-3 py-1.5 text-foreground/90 hover:bg-accent/65 cursor-pointer"
                >
                  <span className="inline-flex items-center gap-2">
                    <Settings className="h-3.5 w-3.5 text-muted-foreground" />
                    <span>Settings</span>
                  </span>
                  <span className="font-mono text-[10px] text-muted-foreground">⌘,</span>
                </button>
                <button
                  type="button"
                  role="menuitem"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenSettingsSection ? onOpenSettingsSection('shortcuts') : onSelectSection('settings');
                  }}
                  className="flex w-full items-center gap-2 px-3 py-1.5 text-foreground/90 hover:bg-accent/65 cursor-pointer"
                >
                  <Keyboard className="h-3.5 w-3.5 text-muted-foreground" />
                  <span>Keyboard Shortcuts</span>
                </button>
                <button
                  type="button"
                  role="menuitem"
                  onClick={() => {
                    setMenuOpen(false);
                    onOpenSettingsSection ? onOpenSettingsSection('accounts') : onSelectSection('settings');
                  }}
                  className="flex w-full items-center gap-2 px-3 py-1.5 text-foreground/90 hover:bg-accent/65 cursor-pointer"
                >
                  <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
                  <span>AI Provider Accounts</span>
                </button>
              </div>

              <div className="border-t border-border/70 py-1">
                <a
                  href="https://github.com/MartinAndreev/conduit"
                  target="_blank"
                  rel="noreferrer"
                  onClick={() => setMenuOpen(false)}
                  className="flex w-full items-center justify-between px-3 py-1.5 text-foreground/90 hover:bg-accent/65"
                >
                  <span>GitHub Repository</span>
                  <ExternalLink className="h-3 w-3 text-muted-foreground" />
                </a>
                {onReconnectWS && (
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setMenuOpen(false);
                      onReconnectWS();
                    }}
                    className="flex w-full items-center gap-2 px-3 py-1.5 text-foreground/90 hover:bg-accent/65 cursor-pointer"
                  >
                    <RefreshCw className="h-3.5 w-3.5 text-muted-foreground" />
                    <span>Reconnect Daemon WS</span>
                  </button>
                )}
              </div>
            </div>
          )}
        </div>
      </div>
    </nav>
  );
}
