import { useState } from 'react';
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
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
  const openSettings = (section: SettingsSectionId) =>
    onOpenSettingsSection ? onOpenSettingsSection(section) : onSelectSection('settings');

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
        <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
          <Tooltip>
            <TooltipTrigger asChild>
              <DropdownMenuTrigger
                aria-label="Conduit menu"
                className={cn(
                  'flex h-8 w-8 items-center justify-center rounded-md transition-colors cursor-pointer',
                  menuOpen
                    ? 'bg-accent text-foreground'
                    : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                )}
              >
                <MoreHorizontal className="h-4 w-4" />
              </DropdownMenuTrigger>
            </TooltipTrigger>
            <TooltipContent side="right">Conduit Menu</TooltipContent>
          </Tooltip>

          <DropdownMenuContent side="right" align="end" aria-label="Conduit quick menu" className="w-56">
            <div className="border-b border-border/70 px-2 pb-1.5 pt-1">
              <div className="font-semibold text-foreground">Conduit v2</div>
              <div className="text-[10.5px] text-muted-foreground">Local-first Multi-Agent Workbench</div>
            </div>
            <DropdownMenuItem className="mt-1" onSelect={() => openSettings('general')}>
              <Settings />
              Settings
              <DropdownMenuShortcut>⌘,</DropdownMenuShortcut>
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => openSettings('shortcuts')}>
              <Keyboard />
              Keyboard Shortcuts
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => openSettings('accounts')}>
              <KeyRound />
              AI Provider Accounts
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <a href="https://github.com/MartinAndreev/conduit" target="_blank" rel="noreferrer">
                GitHub Repository
                <ExternalLink className="ml-auto" />
              </a>
            </DropdownMenuItem>
            {onReconnectWS && (
              <DropdownMenuItem onSelect={onReconnectWS}>
                <RefreshCw />
                Reconnect Daemon WS
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </nav>
  );
}
