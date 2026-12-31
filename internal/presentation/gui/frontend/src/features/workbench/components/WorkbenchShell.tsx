import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Bell,
  Bot,
  Brain,
  ChevronDown,
  Columns2,
  FileCode2,
  GitBranch,
  GitPullRequest,
  Globe,
  Inbox,
  KanbanSquare,
  ListChecks,
  Menu,
  MessageSquare,
  MoreHorizontal,
  PanelLeft,
  PanelRight,
  Plus,
  Settings,
  StickyNote,
  Terminal,
  Users,
  Workflow,
  X,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogCloseButton, DialogContent, DialogTitle } from '@/shared/ui/dialog';
import { useFileViewers } from '../hooks/useFileViewers';
import { useAppMenu } from '../hooks/useAppMenu';
import { useWorkbenchLayout } from '../hooks/useWorkbenchLayout';
import { isActiveThread } from '../hooks/useWorkbenchNavigation';
import { ActivityRail } from './ActivityRail';
import { Sidebar } from './Sidebar';
import { MobileFeedView } from './MobileFeedView';
import { CreateChatModal, type CreateChatModalInput } from './CreateChatModal';
import { CreateProjectModal, type CreateProjectModalInput } from './CreateProjectModal';
import { ProjectSettingsModal, type SaveProjectSettingsInput } from './ProjectSettingsModal';
import { UsageStatusBar } from '@/features/usage';
import { KeepAwakePopover, ResourceMonitorPopover } from '@/features/resources';
import { ChatPanel, composeInChat, type ActiveBotTurn, type ObservedBotTask, type PendingAttachment } from '@/features/chat';
import { FileDiffViewer, QuickOpenModal, type EditorExternalCommand } from '@/features/editor';
import { InspectorPanel } from '@/features/inspector';
import { BotHomeView, BotsDirectoryView } from '@/features/bots';
import { NotificationsView } from '@/features/notifications';
import { SettingsView } from '@/features/settings';
import {
  findPluginTab,
  isPluginTab,
  MAX_OPEN_PANELS,
  PluginIcon,
  PluginPanelSlot,
  pluginTabs,
  PluginWorkbench,
  usePluginList,
} from '@/features/plugins';
import { TasksIntegrationsView } from '@/features/tasks';
import { AutomationsView } from '@/features/automations';
import { ArtifactsView } from '@/features/artifacts';
import { SkillsCatalogView } from '@/features/skills';
import { TerminalPanel } from '@/features/terminal';
import { BrowserPanel } from '@/features/browser';
import { NotesEditorView } from '@/features/notes';
import { ProjectMemoryInspectorView } from '@/features/memory';
import { RemoteAccessPanel } from '@/features/remote';
import { NewsAfterUpdate, UpdateIndicator, useUpdates } from '@/features/updates';
import { pushErrorToast } from '@/shared/ui/toast';
import { movedPath } from '@/shared/lib/movedPath';
import { RailSectionPlaceholder } from './PlaceholderViews';
import type { DaemonTransport } from '@/shared/api/http';
import { cn } from '@/shared/lib/utils';
import { t } from '@/shared/lib/i18n';
import { LinkActionsProvider } from '@/shared/lib/linkActions';
import { openExternalURL } from '@/shared/lib/openExternal';
import {
  GLOBAL_GROUP_PROJECT_ID,
  type ApprovalCardDTO,
  type AutoApproveRuleDTO,
  ArtifactDTO,
  AutomationDTO,
  AutomationRunDTO,
  BotGroupDTO,
  BotMemoryDocument,
  BotMemoryRevision,
  BrowserContextChatPayload,
  CatalogEntryDTO,
  CenterTab,
  ChangesSummaryDTO,
  ChatMessageDTO,
  ConversationContextViewDTO,
  ConversationModelViewDTO,
  CrossLinkDTO,
  EffectiveBotProfile,
  ExternalTaskItem,
  FileContentDTO,
  FileDiffDTO,
  FileTreeResponse,
  HandoverDTO,
  HarnessCatalogItemDTO,
  HarnessQuotaViewDTO,
  HealthStatus,
  InspectorTab,
  Locale,
  ModelSelectionDTO,
  NoteDTO,
  NotificationDTO,
  ProjectMemoryItemDTO,
  PluginTabId,
  ProjectSettingsDTO,
  PullRequestDTO,
  RailSection,
  RegistrySkillItem,
  SettingsSectionId,
  SkillDTO,
  SlashCommandItem,
  StartupState,
  ThreadDTO,
  ThreadSettingsDTO,
  TodoDTO,
  UpdateThreadSettingsPayload,
  GroupChatDefaultsDTO,
  UpsertBotPayload,
  VerificationRunDTO,
  WSConnectionState,
  WorktreeViewDTO,
} from '@/shared/api/types';

export interface WorkbenchShellProps {
  daemonTransport?: DaemonTransport | null;
  /** Empty on a phone, which may not update Conduit. */
  updatesTransport?: DaemonTransport | null;
  machineName?: string;
  locale: Locale;
  onChangeLocale: (locale: Locale) => void;
  wsState: WSConnectionState;
  wsCursor: number;
  onReconnectWS?: () => void;
  health: HealthStatus | null;
  startup: StartupState | null;
  railSection: RailSection;
  onSelectRailSection: (section: RailSection) => void;
  mobilePane?: 'feed' | 'chat';
  onChangeMobilePane?: (pane: 'feed' | 'chat') => void;
  projects: CatalogEntryDTO[];
  threadsByProject: Record<string, ThreadDTO[]>;
  worktreesByProject: Record<string, WorktreeViewDTO[]>;
  prsByProject: Record<string, PullRequestDTO[]>;
  bots: EffectiveBotProfile[];
  botUnreadCounts?: Record<string, number>;
  botLastSnippet?: Record<string, string>;
  botWorkingIds?: Record<string, boolean>;
  threadUnreadCounts?: Record<string, number>;
  threadWorkingKeys?: Record<string, boolean>;
  groups: BotGroupDTO[];
  skills: SkillDTO[];
  harnessesCatalog?: HarnessCatalogItemDTO[];
  onRefreshHarnesses?: () => void | Promise<unknown>;
  conversationModel?: ConversationModelViewDTO | null;
  botHomeModel?: ConversationModelViewDTO | null;
  switchingModel?: boolean;
  onSelectConversationModel?: (selection: ModelSelectionDTO) => void | Promise<unknown>;
  onResetConversationModel?: () => void | Promise<unknown>;
  onSelectBotHomeModel?: (selection: ModelSelectionDTO) => void | Promise<unknown>;
  onResetBotHomeModel?: () => void | Promise<unknown>;
  conversationContext?: ConversationContextViewDTO | null;
  botHomeContext?: ConversationContextViewDTO | null;
  compactingTarget?: string | null;
  onCompactConversation?: (botId?: string) => void | Promise<unknown>;
  onCompactBotHome?: (botId?: string) => void | Promise<unknown>;
  activeSelection:
    | { kind: 'thread'; projectId: string; threadId: string; worktreeId?: string }
    | { kind: 'bot'; botId: string }
    | { kind: 'bots_directory' };
  onSelectThread: (projectId: string, threadId: string, worktreeId?: string) => void;
  onSelectBot: (botId: string, initialTab?: 'home_chat' | 'settings' | 'profile') => void;
  onOpenBotsDirectory?: () => void;
  onToggleBotEnabled?: (botId: string, enabled: boolean) => void;
  onToggleAllBuiltins?: (enabled: boolean) => void;
  onSaveBotProfile?: (botId: string, payload: UpsertBotPayload) => void | Promise<void>;
  onDeleteOrResetBot?: (botId: string, isBuiltin: boolean) => void;
  onCreateBot?: (botId: string, payload: UpsertBotPayload) => void;
  onCreateProject?: (input: CreateProjectModalInput) => Promise<{ projectName?: string } | void> | void;
  onLoadProjectSettings?: (projectId: string) => Promise<ProjectSettingsDTO>;
  onSaveProjectSettings?: (input: SaveProjectSettingsInput) => Promise<void> | void;
  onUnregisterProject?: (projectId: string) => Promise<void> | void;
  onCreateThread?: (projectId: string) => void;
  onArchiveThread?: (projectId: string, threadId: string) => Promise<void> | void;
  onCreateChatRoom?: (input: CreateChatModalInput) => void | Promise<unknown>;
  chatDefaults?: GroupChatDefaultsDTO | null;
  chatMode: 'group' | 'thread_dm';
  activeDMBotId?: string;
  activeSubChatId?: string;
  onSelectChatMode: (mode: 'group' | 'thread_dm', botId?: string, subChatId?: string) => void;
  onCreateSubChat?: (
    title: string,
    botIds: string[],
  ) => Promise<{ id: string; title: string; botIds: string[] } | void> | void;
  messages: ChatMessageDTO[];
  activeBots?: ActiveBotTurn[];
  activeTasks?: ObservedBotTask[];
  onClearCompletedTasks?: () => void;
  chatError?: string | null;
  onDismissChatError?: () => void;
  hasMoreMessages?: boolean;
  loadingOlderMessages?: boolean;
  onLoadOlderMessages?: () => void;
  botHomeMessages?: ChatMessageDTO[];
  botHomeActiveBots?: ActiveBotTurn[];
  botHomeActiveTasks?: ObservedBotTask[];
  onClearBotHomeCompletedTasks?: () => void;
  botHomeChatError?: string | null;
  onDismissBotHomeChatError?: () => void;
  botHomeHasMoreMessages?: boolean;
  botHomeLoadingOlderMessages?: boolean;
  onLoadOlderBotHomeMessages?: () => void;
  slashCommands: SlashCommandItem[];
  threadSettings: ThreadSettingsDTO | null;
  pendingAttachments?: PendingAttachment[];
  onAttachFile?: (file: File) => void;
  onRemoveAttachment?: (id: string) => void;
  onSendMessage: (content: string) => void;
  onStopGeneration?: () => void;
  onStopBotHomeGeneration?: () => void;
  stoppingGeneration?: boolean;
  onSendBrowserContext?: (payload: BrowserContextChatPayload) => void | Promise<void>;
  onSendBotHomeMessage?: (content: string) => void;
  onPauseThread?: () => void;
  onResumeThread?: () => void;
  onUpdateThreadSettings?: (payload: UpdateThreadSettingsPayload) => void | Promise<unknown>;
  onToggleBotInProject?: (bot: EffectiveBotProfile, projectId: string, include: boolean) => void | Promise<unknown>;
  approvals: ApprovalCardDTO[];
  notifications: NotificationDTO[];
  onApproveCard: (id: string) => void;
  onDismissCard: (id: string) => void;
  onAlwaysAllowCard?: (card: ApprovalCardDTO, rule: AutoApproveRuleDTO) => void | Promise<unknown>;
  onMarkNotificationRead: (id: string) => void;
  onDismissNotification: (id: string) => void;
  botMemoryDoc: BotMemoryDocument | null;
  botMemoryRevisions: BotMemoryRevision[];
  botMemoryScope: 'global' | 'project';
  onChangeBotMemoryScope: (scope: 'global' | 'project') => void;
  onSaveBotSoul?: (content: string) => void | Promise<unknown>;
  onSaveBotMemory?: (content: string, summary: string) => void | Promise<unknown>;
  onRollbackBotMemory?: (version: number) => void | Promise<unknown>;
  fileTree: FileTreeResponse | null;
  selectedFilePath?: string;
  openFileTabs?: string[];
  fileContent: FileContentDTO | null;
  onSelectFile: (path: string) => void;
  onCloseFileTab?: (path: string) => void;
  onCloseOtherTabs?: (keepPath: string) => void;
  changes: ChangesSummaryDTO | null;
  selectedDiffPath?: string;
  fileDiff: FileDiffDTO | null;
  onSelectDiffFile: (path: string) => void;
  onRefreshFiles?: () => unknown;
  onPathRenamed?: (from: string, to: string) => void;
  editorViewMode: 'file' | 'diff';
  onChangeEditorViewMode: (mode: 'file' | 'diff') => void;
  todos: TodoDTO[];
  handovers: HandoverDTO[];
  memoryRecords: ProjectMemoryItemDTO[];
  onCreateTodo?: (title: string) => void;
  onToggleTodo?: (todo: TodoDTO) => void;
  onDeleteTodo?: (todoId: string) => void;
  notes: NoteDTO[];
  onCreateNote?: (title: string, content: string) => void | Promise<unknown>;
  onUpdateNote?: (note: NoteDTO, title: string, content: string) => void | Promise<unknown>;
  verifications: VerificationRunDTO[];
  crossLinks: CrossLinkDTO[];
  quota: HarnessQuotaViewDTO | null;
  quotaWindow: 'day' | 'month';
  onChangeQuotaWindow: (window: 'day' | 'month') => void;
  onRefreshQuota?: () => unknown;
  externalTasks?: ExternalTaskItem[];
  onOpenExternalTask?: (task: ExternalTaskItem) => void;
  initialTasksProvider?: 'linear' | 'github' | 'jira' | 'local';
  initialTasksViewMode?: 'list' | 'board';
  automations?: AutomationDTO[];
  automationRuns?: AutomationRunDTO[];
  initialShowCreateAutomation?: boolean;
  onToggleAutomation?: (id: string, enabled: boolean) => void;
  onCreateAutomation?: (item: Omit<AutomationDTO, 'id'>) => void;
  onRunAutomationNow?: (id: string) => void;
  artifacts?: ArtifactDTO[];
  onRefreshArtifacts?: () => void;
  onShareArtifact?: () => void;
  registrySkills?: RegistrySkillItem[];
  onInstallSkill?: (skillId: string) => void;
  onAddSkillRepo?: (repoURL: string) => void;
  initialCenterTab?: CenterTab;
  initialSplitView?: boolean;
  initialInspectorTab?: InspectorTab;
  initialSidebarOpen?: boolean;
  initialInspectorOpen?: boolean;
  initialBotSubTab?: 'home_chat' | 'settings' | 'profile';
}

const CENTER_TABS: Array<{ id: CenterTab; labelKey: string; icon: typeof MessageSquare }> = [
  { id: 'chat', labelKey: 'tabs.chat', icon: MessageSquare },
  { id: 'editor', labelKey: 'tabs.editor', icon: FileCode2 },
  { id: 'notes', labelKey: 'tabs.notes', icon: StickyNote },
  { id: 'memory', labelKey: 'tabs.memory', icon: Brain },
  { id: 'browser', labelKey: 'tabs.browser', icon: Globe },
  { id: 'terminal', labelKey: 'tabs.terminal', icon: Terminal },
];

export function WorkbenchShell(props: WorkbenchShellProps) {
  const {
    locale,
    wsState,
    railSection,
    projects,
    threadsByProject,
    worktreesByProject,
    prsByProject,
    bots,
    activeSelection,
    approvals,
    notifications,
  } = props;

  const { state: layout, dispatch: layoutDispatch } = useWorkbenchLayout({
    initialSidebarOpen: props.initialSidebarOpen,
    initialInspectorOpen: props.initialInspectorOpen,
    initialCenterTab: props.initialCenterTab,
    initialSplitView: props.initialSplitView,
    initialInspectorTab: props.initialInspectorTab,
  });
  const { sidebarOpen, inspectorOpen, splitView, settingsSection, activeNoteId } = layout;
  const [createModalProjectId, setCreateModalProjectId] = useState<string | null>(null);
  const [createProjectOpen, setCreateProjectOpen] = useState(false);
  const [settingsOpenings, setSettingsOpenings] = useState(0);
  const [settingsProjectId, setSettingsProjectId] = useState<string | null>(null);
  const [editorJumpRequest, setEditorJumpRequest] = useState<{
    path: string;
    line: number;
    col?: number;
    nonce: number;
  } | null>(null);
  const [browserNavRequest, setBrowserNavRequest] = useState<{
    url: string;
    newTab: boolean;
    nonce: number;
  } | null>(null);
  const [isMobile, setIsMobile] = useState<boolean>(() =>
    typeof window !== 'undefined' ? window.innerWidth < 640 : false,
  );
  const [uncontrolledMobileView, setUncontrolledMobileView] = useState<'feed' | 'chat'>('feed');
  const mobileView = props.mobilePane ?? uncontrolledMobileView;
  const setMobileView = useCallback(
    (next: 'feed' | 'chat') => {
      if (props.onChangeMobilePane) {
        props.onChangeMobilePane(next);
      } else {
        setUncontrolledMobileView(next);
      }
    },
    [props.onChangeMobilePane],
  );
  const [mobileDrawer, setMobileDrawer] = useState<'none' | 'sidebar' | 'inspector' | 'more'>('none');

  const plugins = usePluginList(props.daemonTransport);
  const viewersFor = useFileViewers(plugins);
  // A phone has one place for a panel, so the panels for the right side open in the center there.
  const centerPlugin = findPluginTab(plugins, layout.centerTab);
  const centerPluginFits = Boolean(centerPlugin && (isMobile || centerPlugin.panel.location === 'center'));
  const centerTab = isPluginTab(layout.centerTab) && !centerPluginFits ? 'chat' : layout.centerTab;
  const inspectorTab =
    isPluginTab(layout.inspectorTab) && (isMobile || !findPluginTab(plugins, layout.inspectorTab))
      ? 'files'
      : layout.inspectorTab;
  const centerPluginTabs = pluginTabs(plugins, 'center', centerTab);
  const rightPluginTabs = pluginTabs(plugins, 'right', inspectorTab);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onResize = () => {
      const compact = window.innerWidth < 640;
      setIsMobile(compact);
      if (!compact) setMobileDrawer('none');
    };
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  // Android / mobile hardware Back handling: close overlays first, then return Chat -> Feed.
  useEffect(() => {
    if (!isMobile || typeof window === 'undefined') return;
    const hasOverlay = mobileDrawer !== 'none';
    const inSubView = railSection !== 'workspace' || mobileView === 'chat';
    if (!hasOverlay && !inSubView) return;

    const currentState = window.history.state as { conduitMobile?: string } | null;
    const tag = hasOverlay ? `drawer:${mobileDrawer}` : `${railSection}:${mobileView}`;
    if (currentState?.conduitMobile !== tag) {
      window.history.pushState({ conduitMobile: tag }, '');
    }

    const onPopState = () => {
      if (mobileDrawer !== 'none') {
        setMobileDrawer('none');
        return;
      }
      if (railSection !== 'workspace') {
        props.onSelectRailSection('workspace');
        setMobileView('feed');
        return;
      }
      if (mobileView === 'chat') {
        setMobileView('feed');
      }
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, [isMobile, mobileDrawer, mobileView, props.onSelectRailSection, railSection, setMobileView]);

  const handleOpenSettings = (section: SettingsSectionId = 'general') => {
    layoutDispatch({ type: 'set_settings_section', section });
    props.onSelectRailSection('settings');
  };

  const { check: checkUpdates } = useUpdates(props.updatesTransport);
  const openGeneralSettings = () => {
    // Settings may be open at another section, and this one was asked for.
    setSettingsOpenings((count) => count + 1);
    handleOpenSettings('general');
  };
  useAppMenu(locale, {
    onSettings: openGeneralSettings,
    onCheckUpdates: () => {
      openGeneralSettings();
      if (props.updatesTransport) {
        checkUpdates.mutate(undefined, { onError: (error) => pushErrorToast(error, t(locale, 'updates.loadFailed')) });
      }
    },
  });

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === ',') {
        e.preventDefault();
        layoutDispatch({ type: 'set_settings_section', section: 'general' });
        props.onSelectRailSection('settings');
      } else if ((e.metaKey || e.ctrlKey) && e.key === '\\') {
        e.preventDefault();
        layoutDispatch({ type: 'toggle_split_view' });
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'b' && !e.shiftKey) {
        const tag = (e.target as HTMLElement | null)?.tagName;
        if (tag !== 'INPUT' && tag !== 'TEXTAREA') {
          e.preventDefault();
          layoutDispatch({ type: 'toggle_sidebar' });
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [layoutDispatch, props.onSelectRailSection]);

  const pendingApprovalsCount = approvals.filter((a) => a.status === 'pending').length;
  const unreadNotifsCount = notifications.filter((n) => !n.read_at && !n.dismissed_at).length;

  const isGlobalGroupChat =
    activeSelection.kind === 'thread' && activeSelection.projectId === GLOBAL_GROUP_PROJECT_ID;
  const activeProject =
    activeSelection.kind === 'thread' && !isGlobalGroupChat
      ? projects.find((p) => p.project.id === activeSelection.projectId)?.project
      : undefined;
  const activeThread =
    activeSelection.kind === 'thread'
      ? (threadsByProject[activeSelection.projectId] ?? []).find((th) => th.id === activeSelection.threadId)
      : undefined;
  const activeWorktree =
    activeSelection.kind === 'thread'
      ? (worktreesByProject[activeSelection.projectId] ?? []).find(
          (w) =>
            (activeSelection.worktreeId && w.worktree.ID === activeSelection.worktreeId) ||
            (!activeSelection.worktreeId && w.worktree.ThreadID === activeSelection.threadId && w.worktree.Role === 'integration'),
        )
      : undefined;
  const activeBot =
    activeSelection.kind === 'bot' ? bots.find((b) => b.id === activeSelection.botId) : undefined;
  const hasActiveThread =
    activeSelection.kind === 'thread' &&
    Boolean(activeSelection.projectId) &&
    Boolean(activeSelection.threadId);
  const hasActiveProjectThread = hasActiveThread && !isGlobalGroupChat;

  const mobileRecentThreads = useMemo(() => {
    const out: Array<{
      projectId: string;
      projectName: string;
      thread: ThreadDTO;
      isGlobal: boolean;
      updatedMs: number;
    }> = [];
    const seen = new Set<string>();
    const addList = (projectId: string, projectName: string, isGlobal: boolean) => {
      for (const thread of (threadsByProject[projectId] ?? []).filter(isActiveThread)) {
        const key = `${projectId}:${thread.id}`;
        if (seen.has(key)) continue;
        seen.add(key);
        out.push({
          projectId,
          projectName,
          thread,
          isGlobal,
          updatedMs: Date.parse(thread.updated_at || thread.created_at || '') || 0,
        });
      }
    };
    addList(GLOBAL_GROUP_PROJECT_ID, 'Global Group', true);
    for (const p of projects) {
      addList(p.project.id, p.project.name, false);
    }
    return out.sort((a, b) => b.updatedMs - a.updatedMs).slice(0, 8);
  }, [projects, threadsByProject]);

  const mobileRailTitle = useMemo(() => {
    switch (railSection) {
      case 'notifications':
        return 'Approvals & Inbox';
      case 'kanban':
        return 'Board';
      case 'automations':
        return 'Automations';
      case 'settings':
        return 'Settings';
      case 'artifacts':
        return 'Artifacts';
      case 'skills':
        return 'Skills';
      case 'remote':
        return 'Remote Access';
      default:
        return 'Conduit';
    }
  }, [railSection]);

  const [quickOpenOpen, setQuickOpenOpen] = useState(false);
  const [editorExternalCmd, setEditorExternalCmd] = useState<EditorExternalCommand | null>(null);
  const [recentFiles, setRecentFiles] = useState<string[]>([]);
  const closedTabsRef = useRef<string[]>([]);

  const handlePathRenamed = (from: string, to: string) => {
    props.onPathRenamed?.(from, to);
    setRecentFiles((prev) => prev.map((path) => movedPath(path, from, to)));
  };

  const handleOpenFile = useCallback(
    (path: string, line?: number, col?: number) => {
      props.onSelectFile(path);
      props.onChangeEditorViewMode('file');
      setRecentFiles((prev) => [path, ...prev.filter((p) => p !== path)].slice(0, 25));
      if (railSection !== 'workspace') {
        props.onSelectRailSection('workspace');
      }
      layoutDispatch({ type: 'open_editor_if_single' });
      if (typeof line === 'number' && line > 0) {
        setEditorJumpRequest({ path, line, col, nonce: Date.now() + Math.random() });
      }
    },
    [layoutDispatch, props.onChangeEditorViewMode, props.onSelectFile, props.onSelectRailSection, railSection],
  );

  const handleCloseFileTab = useCallback(
    (path: string) => {
      closedTabsRef.current = [path, ...closedTabsRef.current.filter((p) => p !== path)].slice(0, 20);
      props.onCloseFileTab?.(path);
    },
    [props.onCloseFileTab],
  );

  const handleCloseOtherTabs = useCallback(
    (keepPath: string) => {
      for (const p of props.openFileTabs ?? []) {
        if (p !== keepPath) {
          closedTabsRef.current = [p, ...closedTabsRef.current.filter((x) => x !== p)].slice(0, 20);
        }
      }
      props.onCloseOtherTabs?.(keepPath);
    },
    [props.onCloseOtherTabs, props.openFileTabs],
  );

  const handleOpenInConduitBrowser = useCallback(
    (url: string, options?: { newTab?: boolean }) => {
      const inProjectThread = activeSelection.kind === 'thread' && !isGlobalGroupChat;
      if (!inProjectThread) {
        const fallbackProject = projects.find(
          (p) => (threadsByProject[p.project.id]?.length ?? 0) > 0,
        );
        const fallbackThread = fallbackProject
          ? threadsByProject[fallbackProject.project.id]?.[0]
          : undefined;
        if (fallbackProject && fallbackThread) {
          props.onSelectThread(fallbackProject.project.id, fallbackThread.id);
        } else {
          openExternalURL(url);
          return;
        }
      }
      if (railSection !== 'workspace') {
        props.onSelectRailSection('workspace');
      }
      layoutDispatch({ type: 'set_center_tab', tab: 'browser' });
      setBrowserNavRequest({
        url,
        newTab: Boolean(options?.newTab),
        nonce: Date.now() + Math.random(),
      });
    },
    [
      activeSelection.kind,
      isGlobalGroupChat,
      layoutDispatch,
      projects,
      props.onSelectRailSection,
      props.onSelectThread,
      railSection,
      threadsByProject,
    ],
  );

  const handleOpenLinkSettings = useCallback(() => {
    layoutDispatch({ type: 'set_settings_section', section: 'general' });
    props.onSelectRailSection('settings');
  }, [layoutDispatch, props.onSelectRailSection]);

  const workspaceRoots = useMemo(() => {
    const roots: string[] = [];
    if (activeWorktree?.worktree.CanonicalPath) roots.push(activeWorktree.worktree.CanonicalPath);
    if (activeProject?.canonical_path && !roots.includes(activeProject.canonical_path)) {
      roots.push(activeProject.canonical_path);
    }
    return roots;
  }, [activeProject?.canonical_path, activeWorktree?.worktree.CanonicalPath]);

  const linkActionsValue = useMemo(
    () => ({
      workspaceRoots,
      onOpenFileInEditor: handleOpenFile,
      onOpenInConduitBrowser: handleOpenInConduitBrowser,
      onOpenLinkSettings: handleOpenLinkSettings,
    }),
    [handleOpenFile, handleOpenInConduitBrowser, handleOpenLinkSettings, workspaceRoots],
  );

  const activeProjectId = hasActiveProjectThread && activeSelection.kind === 'thread' ? activeSelection.projectId : undefined;
  const activeWorktreeId =
    activeSelection.kind === 'thread' ? activeWorktree?.worktree.ID || activeSelection.worktreeId : undefined;

  // Global VS Code-lite keyboard shortcuts (⌘P Quick Open, ⌘⇧F Search, ⌘⇧H Replace, ⌘⇧O Symbols, ⌘W Close Tab, ⌘⇧T Reopen Tab, ⌃Tab Cycle Tabs).
  useEffect(() => {
    if (!activeProjectId) return;
    const onKeyDown = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      const key = e.key.toLowerCase();
      const target = e.target as HTMLElement | null;
      const inEditable =
        target &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT') &&
        !target.closest('.cm-editor');

      // ⌘P: Quick Open File
      if (mod && !e.shiftKey && !e.altKey && key === 'p') {
        e.preventDefault();
        setQuickOpenOpen(true);
        return;
      }

      // ⌘⇧F: Worktree Search / ⌘⇧H: Worktree Replace
      if (mod && e.shiftKey && !e.altKey && (key === 'f' || key === 'h')) {
        e.preventDefault();
        if (railSection !== 'workspace') props.onSelectRailSection('workspace');
        props.onChangeEditorViewMode('file');
        layoutDispatch({ type: 'open_editor_if_single' });
        setEditorExternalCmd({ kind: key === 'h' ? 'replace' : 'search', nonce: Date.now() + Math.random() });
        return;
      }

      // ⌘⇧O: Go to Symbol in active editor file
      if (mod && e.shiftKey && !e.altKey && key === 'o' && props.selectedFilePath) {
        e.preventDefault();
        if (railSection !== 'workspace') props.onSelectRailSection('workspace');
        props.onChangeEditorViewMode('file');
        layoutDispatch({ type: 'open_editor_if_single' });
        setEditorExternalCmd({ kind: 'symbols', nonce: Date.now() + Math.random() });
        return;
      }

      // ⌘⇧T: Reopen last closed editor tab
      if (mod && e.shiftKey && !e.altKey && key === 't' && !inEditable) {
        const last = closedTabsRef.current.shift();
        if (last) {
          e.preventDefault();
          handleOpenFile(last);
        }
        return;
      }

      // ⌘W: Close active editor tab (when editor is visible & has open tabs)
      const editorVisible = splitView || centerTab === 'editor';
      if (mod && !e.shiftKey && !e.altKey && key === 'w' && editorVisible && (props.openFileTabs?.length ?? 0) > 0 && !inEditable) {
        e.preventDefault();
        setEditorExternalCmd({ kind: 'close_active_tab', nonce: Date.now() + Math.random() });
        return;
      }

      // ⌃Tab / ⌃⇧Tab: Cycle open editor tabs
      if (e.ctrlKey && !e.metaKey && !e.altKey && e.key === 'Tab' && editorVisible && (props.openFileTabs?.length ?? 0) > 1) {
        e.preventDefault();
        const tabs = props.openFileTabs ?? [];
        const curIdx = props.selectedFilePath ? tabs.indexOf(props.selectedFilePath) : 0;
        const delta = e.shiftKey ? -1 : 1;
        const nextIdx = (curIdx + delta + tabs.length) % tabs.length;
        handleOpenFile(tabs[nextIdx]);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    activeProjectId,
    centerTab,
    handleOpenFile,
    layoutDispatch,
    props.onChangeEditorViewMode,
    props.onSelectRailSection,
    props.openFileTabs,
    props.selectedFilePath,
    railSection,
    splitView,
  ]);

  const handleOpenPluginSettings = useCallback(() => {
    setMobileDrawer('none');
    layoutDispatch({ type: 'set_settings_section', section: 'plugins' });
    props.onSelectRailSection('settings');
  }, [layoutDispatch, props.onSelectRailSection]);

  const handleCompose = useCallback(
    (text: string, visible: boolean) => {
      composeInChat(text);
      // A panel behind another tab must not take the person away from what they are doing.
      if (visible && !splitView) layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
    },
    [layoutDispatch, splitView],
  );

  const handleOpenDiff = (path: string) => {
    props.onSelectDiffFile(path);
    props.onChangeEditorViewMode('diff');
    layoutDispatch({ type: 'open_editor_if_single' });
  };

  const openMobilePanel = (tab: PluginTabId) => {
    setMobileDrawer('none');
    props.onSelectRailSection('workspace');
    layoutDispatch({ type: 'set_center_tab', tab });
    setMobileView('chat');
  };

  const isMacDesktop =
    typeof window !== 'undefined' &&
    Boolean(window.go?.main?.App) &&
    /Mac/i.test(navigator.platform || navigator.userAgent);

  return (
    <LinkActionsProvider value={linkActionsValue}>
    <PluginWorkbench
      plugins={plugins}
      transport={props.daemonTransport ?? null}
      locale={locale}
      projectId={activeProjectId}
      worktreeId={activeWorktreeId}
      maxOpen={isMobile ? MAX_OPEN_PANELS.phone : MAX_OPEN_PANELS.desktop}
      onOpenSettings={handleOpenPluginSettings}
      onCompose={handleCompose}
    >
    <div className="flex h-dvh w-full flex-col overflow-hidden bg-background text-foreground">
      {isMacDesktop && (
        <div
          style={{ ['--wails-draggable' as string]: 'drag' }}
          onDoubleClick={() => {
            void window.go?.main?.App?.ToggleMaximise?.();
          }}
          className="flex h-9 shrink-0 items-center justify-between border-b border-border/80 bg-panel/95 pl-[78px] pr-3 select-none"
        >
          <div className="flex items-center gap-2 min-w-0">
            <span className="text-[11.5px] font-semibold tracking-tight text-foreground/90">
              Conduit
            </span>
            {railSection === 'workspace' && (
              <div
                style={{ ['--wails-draggable' as string]: 'no-drag' }}
                onDoubleClick={(e) => e.stopPropagation()}
              >
                <Button
                  size="icon-sm"
                  variant={sidebarOpen ? 'secondary' : 'ghost'}
                  onClick={() => layoutDispatch({ type: 'toggle_sidebar' })}
                  aria-label="Toggle sidebar"
                  title="Toggle sidebar"
                >
                  <PanelLeft className="h-3.5 w-3.5" />
                </Button>
              </div>
            )}
          </div>
          <div className="flex items-center gap-2 text-[11px] text-muted-foreground truncate">
            {activeProject?.name && activeThread?.title
              ? `${activeProject.name} / ${activeThread.title}`
              : activeBot?.name
                ? `${activeBot.name} (${activeBot.handle})`
                : isGlobalGroupChat && activeThread?.title
                  ? activeThread.title
                  : ''}
          </div>
        </div>
      )}
      <div className="relative flex min-h-0 flex-1 overflow-hidden">
      {/* Zone 1: Thin Activity Rail (~44px) — hidden on compact mobile viewports (<768px) */}
      {!isMobile && (
        <ActivityRail
          activeSection={railSection}
          onSelectSection={props.onSelectRailSection}
          onOpenSettingsSection={handleOpenSettings}
          onReconnectWS={props.onReconnectWS}
          unreadNotifications={unreadNotifsCount}
          pendingApprovals={pendingApprovalsCount}
          wsState={wsState}
          locale={locale}
        />
      )}

      {/* Zone 2: Collapsible Left Sidebar (~264px) — inline on desktop, slide-over drawer on mobile */}
      {!isMobile && sidebarOpen && railSection === 'workspace' && (
        <Sidebar
          projects={projects}
          threadsByProject={threadsByProject}
          worktreesByProject={worktreesByProject}
          prsByProject={prsByProject}
          bots={bots}
          botUnreadCounts={props.botUnreadCounts}
          botLastSnippet={props.botLastSnippet}
          botWorkingIds={props.botWorkingIds}
          threadUnreadCounts={props.threadUnreadCounts}
          threadWorkingKeys={props.threadWorkingKeys}
          activeSelection={activeSelection}
          onSelectThread={props.onSelectThread}
          onSelectBot={(botId) => props.onSelectBot(botId, 'home_chat')}
          onCreateProject={props.onCreateProject ? () => setCreateProjectOpen(true) : undefined}
          onOpenProjectSettings={
            props.onLoadProjectSettings && props.onSaveProjectSettings
              ? (projectId) => setSettingsProjectId(projectId)
              : undefined
          }
          onCreateThread={(projectId) => {
            if (props.onCreateChatRoom) {
              setCreateModalProjectId(projectId);
            } else {
              props.onCreateThread?.(projectId);
            }
          }}
          onArchiveThread={props.onArchiveThread}
          onCreateGroupChat={
            props.onCreateChatRoom ? () => setCreateModalProjectId(GLOBAL_GROUP_PROJECT_ID) : undefined
          }
          onToggleBotInProject={props.onToggleBotInProject}
          onManageBots={props.onOpenBotsDirectory}
          quota={props.quota}
          quotaWindow={props.quotaWindow}
          onChangeQuotaWindow={props.onChangeQuotaWindow}
          onRefreshQuota={props.onRefreshQuota}
          locale={locale}
        />
      )}

      {/* Zone 3 + Zone 4 Container */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        {isMobile && railSection !== 'workspace' && (
          <header className="flex min-h-11 shrink-0 items-center justify-between gap-2 border-b border-border bg-panel/85 px-2.5 pt-[env(safe-area-inset-top)] select-none">
            <div className="flex items-center gap-2 min-w-0">
              <Button
                size="icon-sm"
                variant="ghost"
                onClick={() => setMobileDrawer('sidebar')}
                aria-label="Open sidebar menu"
                title="Open sidebar"
                className="h-8 w-8 shrink-0"
              >
                <Menu className="h-4 w-4" />
              </Button>
              <span className="text-sm font-semibold text-foreground truncate">{mobileRailTitle}</span>
            </div>
          </header>
        )}
        {railSection === 'notifications' ? (
          <NotificationsView
            approvals={approvals}
            notifications={notifications}
            onApproveCard={props.onApproveCard}
            onDismissCard={props.onDismissCard}
            onAlwaysAllowCard={props.onAlwaysAllowCard}
            onMarkRead={props.onMarkNotificationRead}
            onDismissNotification={props.onDismissNotification}
            locale={locale}
          />
        ) : railSection === 'settings' ? (
          <SettingsView
            key={settingsOpenings}
            locale={locale}
            onChangeLocale={props.onChangeLocale}
            health={props.health}
            startup={props.startup}
            bots={bots}
            projects={projects}
            skills={props.skills}
            harnessesCatalog={props.harnessesCatalog}
            quota={props.quota}
            wsState={wsState}
            wsCursor={props.wsCursor}
            daemonTransport={props.daemonTransport ?? null}
            updatesTransport={props.updatesTransport ?? null}
            initialSection={settingsSection}
            onReconnectWS={props.onReconnectWS}
            onRefreshQuota={props.onRefreshQuota}
            onBackToApp={() => props.onSelectRailSection('workspace')}
            onNavigateRail={props.onSelectRailSection}
            onOpenBotsDirectory={() => {
              props.onSelectRailSection('workspace');
              props.onOpenBotsDirectory?.();
            }}
          />
        ) : railSection === 'kanban' ? (
          <TasksIntegrationsView
            transport={props.daemonTransport ?? null}
            projects={projects}
            bots={bots}
            groups={props.groups}
            activeProjectId={activeProject?.id}
            tasks={props.externalTasks ?? []}
            initialProvider={props.initialTasksProvider ?? (props.daemonTransport ? 'local' : 'linear')}
            initialViewMode={props.initialTasksViewMode ?? (props.daemonTransport ? 'board' : 'list')}
            onOpenTaskWorkspace={props.onOpenExternalTask}
            onOpenIntegrations={() => handleOpenSettings('integrations')}
            onNavigateToThread={(projectId, threadId) => {
              props.onSelectThread(projectId, threadId);
              props.onSelectRailSection('workspace');
            }}
          />
        ) : railSection === 'automations' ? (
          <AutomationsView
            transport={props.daemonTransport}
            projects={props.projects}
            bots={props.bots}
            automations={props.automations ?? []}
            runs={props.automationRuns ?? []}
            initialShowCreateModal={props.initialShowCreateAutomation}
            onToggleAutomation={props.onToggleAutomation}
            onCreateAutomation={props.onCreateAutomation}
            onRunNow={props.onRunAutomationNow}
          />
        ) : railSection === 'artifacts' ? (
          <ArtifactsView
            artifacts={props.artifacts ?? []}
            onRefresh={props.onRefreshArtifacts}
            onShareFile={props.onShareArtifact}
          />
        ) : railSection === 'skills' ? (
          <SkillsCatalogView
            skills={
              props.registrySkills ??
              props.skills.map((s) => ({
                id: s.id,
                name: s.name,
                slashCommand: `/${s.id}`,
                description: s.description ?? '',
                repoURL: s.source === 'project' ? '.conduit/skills' : '~/.conduit/skills',
                author: s.source === 'project' ? 'workspace' : 'local',
                tags: s.source ? [s.source] : [],
                installed: true,
                body: s.body ?? '',
              }))
            }
            onInstallSkill={props.onInstallSkill}
            onAddRepoSource={props.onAddSkillRepo}
          />
        ) : railSection === 'remote' ? (
          <RemoteAccessPanel transport={props.daemonTransport} />
        ) : railSection !== 'workspace' ? (
          <RailSectionPlaceholder section={railSection} />
        ) : isMobile && mobileView === 'feed' ? (
          <MobileFeedView
            bots={bots}
            botWorkingIds={props.botWorkingIds}
            botUnreadCounts={props.botUnreadCounts}
            projects={projects}
            threadsByProject={threadsByProject}
            worktreesByProject={worktreesByProject}
            threadWorkingKeys={props.threadWorkingKeys}
            threadUnreadCounts={props.threadUnreadCounts}
            approvals={props.approvals}
            wsState={wsState}
            machineName={props.machineName}
            onSelectBot={(botId) => {
              props.onSelectBot(botId, 'home_chat');
              setMobileView('chat');
            }}
            onSelectThread={(projectId, threadId, worktreeId) => {
              props.onSelectThread(projectId, threadId, worktreeId);
              layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
              setMobileView('chat');
            }}
            onOpenApprovals={() => {
              setMobileDrawer('none');
              props.onSelectRailSection('notifications');
            }}
            onOpenSidebar={() => setMobileDrawer('sidebar')}
            onOpenNewChat={() => {
              const targetProject =
                (activeSelection.kind === 'thread' && activeSelection.projectId) ||
                projects[0]?.project.id ||
                GLOBAL_GROUP_PROJECT_ID;
              setCreateModalProjectId(targetProject);
            }}
            onOpenBotsDirectory={() => {
              props.onOpenBotsDirectory?.();
              setMobileView('chat');
            }}
          />
        ) : (
          <>
            {/* Compact Top Workbench Bar */}
            <header className="flex min-h-11 md:min-h-10 md:h-10 shrink-0 items-center justify-between gap-2 border-b border-border bg-panel/75 px-2.5 pt-[env(safe-area-inset-top)] md:pt-0 select-none">
              <div className="flex items-center gap-1.5 min-w-0">
                {isMobile ? (
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    onClick={() => setMobileDrawer('sidebar')}
                    aria-label="Open sidebar menu"
                    title="Open sidebar"
                    className="h-8 w-8 shrink-0"
                  >
                    <Menu className="h-4 w-4" />
                  </Button>
                ) : (
                  !isMacDesktop && (
                    <Button
                      size="icon-sm"
                      variant={sidebarOpen ? 'secondary' : 'ghost'}
                      onClick={() => layoutDispatch({ type: 'toggle_sidebar' })}
                      aria-label="Toggle sidebar"
                      title="Toggle sidebar"
                    >
                      <PanelLeft className="h-3.5 w-3.5" />
                    </Button>
                  )
                )}

                {activeSelection.kind === 'bots_directory' ? (
                  <div className="flex items-center gap-1.5 min-w-0 pl-1">
                    <span className="text-xs font-semibold truncate">Bots Directory</span>
                    <Badge variant="secondary" className="text-[10px]">
                      {bots.filter((b) => b.enabled).length}/{bots.length} active
                    </Badge>
                  </div>
                ) : activeSelection.kind === 'bot' && activeBot ? (
                  isMobile ? (
                    <button
                      type="button"
                      onClick={() => setMobileDrawer('sidebar')}
                      className="flex items-center gap-1.5 min-w-0 pl-0.5 text-left cursor-pointer"
                    >
                      <span className="text-xs font-semibold truncate">{activeBot.name}</span>
                      <Badge variant="default" className="font-mono text-[10px] shrink-0">
                        DM
                      </Badge>
                      <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                    </button>
                  ) : (
                    <div className="flex items-center gap-1.5 min-w-0 pl-1">
                      <span className="text-xs font-semibold truncate">{activeBot.name}</span>
                      <Badge variant="default" className="font-mono text-[10px]">
                        Home DM
                      </Badge>
                    </div>
                  )
                ) : isGlobalGroupChat ? (
                  <div className="flex items-center gap-1.5 min-w-0 pl-1">
                    <Users className="h-3.5 w-3.5 text-violet-400 shrink-0" />
                    <span className="text-xs font-semibold text-foreground truncate">
                      {activeThread?.title ?? 'Group Chat'}
                    </span>
                    <Badge variant="default" className="font-mono text-[10px] shrink-0">
                      Global Group
                    </Badge>
                  </div>
                ) : isMobile ? (
                  <button
                    type="button"
                    onClick={() => setMobileDrawer('sidebar')}
                    className="flex items-center gap-1.5 min-w-0 pl-0.5 text-left cursor-pointer"
                  >
                    {hasActiveThread ? (
                      <>
                        <span className="text-xs text-muted-foreground truncate">
                          {activeProject?.name ?? 'Workspace'}
                        </span>
                        <span className="text-muted-foreground/50">/</span>
                        <span className="text-xs font-semibold text-foreground truncate">
                          {activeThread?.title ?? 'Chat'}
                        </span>
                      </>
                    ) : (
                      <span className="text-xs font-semibold text-foreground truncate">
                        Choose a chat
                      </span>
                    )}
                    <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                  </button>
                ) : (
                  <div className="flex items-center gap-1.5 min-w-0 pl-1">
                    <span className="text-xs text-muted-foreground truncate">{activeProject?.name ?? 'Workspace'}</span>
                    <span className="text-muted-foreground/50">/</span>
                    <span className="text-xs font-semibold text-foreground truncate">
                      {activeThread?.title ?? 'Select a thread'}
                    </span>
                    {activeWorktree && (
                      <Badge variant="outline" className="hidden md:inline-flex font-mono text-[10px] max-w-[190px] truncate">
                        <GitBranch className="h-2.5 w-2.5 shrink-0 text-sky-400" />
                        <span className="truncate">{activeWorktree.worktree.BranchName}</span>
                      </Badge>
                    )}
                  </div>
                )}
              </div>

              {/* Center Tab Switcher + Split Toggle + Inspector Toggle (desktop) or compact Inspector trigger (mobile) */}
              {hasActiveProjectThread && (
                isMobile ? (
                  <div className="flex items-center gap-1 shrink-0">
                    <Button
                      size="icon-sm"
                      variant={mobileDrawer === 'inspector' ? 'secondary' : 'ghost'}
                      onClick={() => {
                        layoutDispatch({ type: 'set_inspector_tab', tab: 'pr' });
                        setMobileDrawer((cur) => (cur === 'inspector' ? 'none' : 'inspector'));
                      }}
                      aria-label="Open PR and info inspector"
                      title="PR & Info"
                      className="h-8 w-8"
                    >
                      <PanelRight className="h-4 w-4" />
                    </Button>
                  </div>
                ) : (
                  <div className="flex items-center gap-1 shrink-0">
                    <div className="inline-flex items-center rounded-md border border-border bg-background/80 p-0.5">
                      {CENTER_TABS.map(({ id, labelKey, icon: Icon }) => {
                        const active = centerTab === id;
                        return (
                          <button
                            key={id}
                            type="button"
                            onClick={() => layoutDispatch({ type: 'set_center_tab', tab: id })}
                            className={cn(
                              'inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-colors cursor-pointer',
                              active
                                ? 'bg-accent text-foreground shadow-xs'
                                : 'text-muted-foreground hover:text-foreground',
                            )}
                          >
                            <Icon className="h-3 w-3" />
                            <span className="hidden lg:inline">{t(locale, labelKey)}</span>
                          </button>
                        );
                      })}
                      {centerPluginTabs.length > 0 && (
                        <div className="flex max-w-[22vw] items-center overflow-x-auto border-l border-border/70 [scrollbar-width:none]">
                          {centerPluginTabs.map(({ id, plugin, panel }) => {
                            const active = centerTab === id;
                            return (
                              <button
                                key={id}
                                type="button"
                                aria-label={panel.title}
                                title={`${panel.title} (${plugin.name})`}
                                onClick={() => layoutDispatch({ type: 'set_center_tab', tab: id })}
                                className={cn(
                                  'inline-flex shrink-0 items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-colors cursor-pointer',
                                  active
                                    ? 'bg-accent text-foreground shadow-xs'
                                    : 'text-muted-foreground hover:text-foreground',
                                )}
                              >
                                <PluginIcon name={panel.icon} className="h-3 w-3 shrink-0" />
                                <span className="hidden max-w-32 truncate lg:inline">{panel.title}</span>
                              </button>
                            );
                          })}
                        </div>
                      )}
                    </div>

                    <Button
                      size="sm"
                      variant={splitView ? 'default' : 'outline'}
                      onClick={() => layoutDispatch({ type: 'toggle_split_view' })}
                      aria-pressed={splitView}
                      title="Split View (Chat + Editor/Diff)"
                    >
                      <Columns2 className="h-3 w-3" />
                      <span className="hidden sm:inline">{t(locale, 'action.split')}</span>
                    </Button>

                    <Button
                      size="icon-sm"
                      variant={inspectorOpen ? 'secondary' : 'ghost'}
                      onClick={() => layoutDispatch({ type: 'toggle_inspector' })}
                      aria-label="Toggle right inspector"
                      title="Toggle right inspector"
                    >
                      <PanelRight className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                )
              )}
            </header>

            {/* Main Split Body + Right Inspector */}
            <div className="flex min-h-0 flex-1 overflow-hidden">
              {/* Zone 3: Spacious Central Canvas */}
              <main className="flex min-w-0 flex-1 overflow-hidden">
                {isMobile && activeSelection.kind === 'thread' && !hasActiveThread ? (
                  <div className="flex h-full w-full flex-col overflow-y-auto px-4 py-5 space-y-5">
                    <div className="space-y-1">
                      <h2 className="text-base font-semibold text-foreground">Choose a conversation</h2>
                      <p className="text-xs text-muted-foreground">
                        Pick a bot or thread below, or open the sidebar menu to browse all projects.
                      </p>
                    </div>

                    <div className="flex items-center gap-2">
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setMobileDrawer('sidebar')}
                        className="flex-1 gap-1.5"
                      >
                        <Menu className="h-3.5 w-3.5" />
                        <span>Browse Sidebar</span>
                      </Button>
                      {props.onCreateChatRoom && (
                        <Button
                          size="sm"
                          onClick={() =>
                            setCreateModalProjectId(projects[0]?.project.id ?? GLOBAL_GROUP_PROJECT_ID)
                          }
                          className="flex-1 gap-1.5"
                        >
                          <Plus className="h-3.5 w-3.5" />
                          <span>New Chat</span>
                        </Button>
                      )}
                    </div>

                    {bots.some((b) => b.enabled) && (
                      <section className="space-y-2">
                        <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                          Direct Bot Chats
                        </div>
                        <div className="flex flex-wrap gap-1.5">
                          {bots
                            .filter((b) => b.enabled)
                            .slice(0, 6)
                            .map((bot) => (
                              <button
                                key={bot.id}
                                type="button"
                                onClick={() => {
                                  props.onSelectBot(bot.id, 'home_chat');
                                  setMobileView('chat');
                                }}
                                className="inline-flex items-center gap-1.5 rounded-full border border-border bg-card px-3 py-1.5 text-xs font-medium text-foreground active:bg-accent cursor-pointer"
                              >
                                <Bot className="h-3.5 w-3.5 text-violet-400" />
                                <span>{bot.name}</span>
                              </button>
                            ))}
                        </div>
                      </section>
                    )}

                    {mobileRecentThreads.length > 0 && (
                      <section className="space-y-2">
                        <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                          Recent Threads
                        </div>
                        <div className="divide-y divide-border/50 rounded-2xl border border-border/70 bg-card/50 overflow-hidden">
                          {mobileRecentThreads.map((item) => (
                            <button
                              key={`${item.projectId}:${item.thread.id}`}
                              type="button"
                              onClick={() => {
                                props.onSelectThread(
                                  item.projectId,
                                  item.thread.id,
                                  item.thread.integration_worktree_id,
                                );
                                layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
                                setMobileView('chat');
                              }}
                              className="flex w-full items-center justify-between gap-3 px-3.5 py-3 text-left active:bg-accent/50 cursor-pointer"
                            >
                              <div className="flex items-center gap-2.5 min-w-0">
                                {item.isGlobal ? (
                                  <Users className="h-4 w-4 shrink-0 text-violet-400" />
                                ) : (
                                  <MessageSquare className="h-4 w-4 shrink-0 text-muted-foreground" />
                                )}
                                <div className="min-w-0">
                                  <div className="truncate text-sm font-medium text-foreground">
                                    {item.thread.title}
                                  </div>
                                  <div className="truncate text-xs text-muted-foreground">
                                    {item.projectName}
                                  </div>
                                </div>
                              </div>
                            </button>
                          ))}
                        </div>
                      </section>
                    )}
                  </div>
                ) : activeSelection.kind === 'bots_directory' ? (
                  <div className="flex-1 min-w-0 h-full">
                    <BotsDirectoryView
                      bots={bots}
                      harnessesCatalog={props.harnessesCatalog}
                      onToggleBotEnabled={(id, en) => props.onToggleBotEnabled?.(id, en)}
                      onToggleAllBuiltins={props.onToggleAllBuiltins}
                      onOpenBotSettings={(id) => props.onSelectBot(id, 'settings')}
                      onOpenBotChat={(id) => props.onSelectBot(id, 'home_chat')}
                      onCreateBot={(id, payload) => props.onCreateBot?.(id, payload)}
                    />
                  </div>
                ) : activeSelection.kind === 'bot' && activeBot ? (
                  <div className="flex-1 min-w-0 h-full">
                    <BotHomeView
                      bot={activeBot}
                      allBots={bots}
                      projects={projects}
                      messages={props.botHomeMessages ?? []}
                      activeBots={props.botHomeActiveBots}
                      activeTasks={props.botHomeActiveTasks}
                      onClearCompletedTasks={props.onClearBotHomeCompletedTasks}
                      transport={props.daemonTransport}
                      chatError={props.botHomeChatError}
                      onDismissChatError={props.onDismissBotHomeChatError}
                      hasMoreMessages={props.botHomeHasMoreMessages}
                      loadingOlderMessages={props.botHomeLoadingOlderMessages}
                      onLoadOlderMessages={props.onLoadOlderBotHomeMessages}
                      slashCommands={props.slashCommands}
                      pendingAttachments={props.pendingAttachments}
                      onAttachFile={props.onAttachFile}
                      onRemoveAttachment={props.onRemoveAttachment}
                      memoryDoc={props.botMemoryDoc}
                      memoryRevisions={props.botMemoryRevisions}
                      memoryScope={props.botMemoryScope}
                      onChangeMemoryScope={props.onChangeBotMemoryScope}
                      skills={props.skills}
                      harnessesCatalog={props.harnessesCatalog}
                      conversationModel={props.botHomeModel}
                      switchingModel={props.switchingModel}
                      onSelectConversationModel={props.onSelectBotHomeModel}
                      onResetConversationModel={props.onResetBotHomeModel}
                      onRefreshHarnesses={props.onRefreshHarnesses}
                      conversationContext={props.botHomeContext}
                      compactingTarget={props.compactingTarget}
                      onCompactConversation={props.onCompactBotHome}
                      onSendMessage={(content) => props.onSendBotHomeMessage?.(content)}
                      onStopGeneration={props.onStopBotHomeGeneration}
                      stopping={props.stoppingGeneration}
                      onSaveSoul={props.onSaveBotSoul}
                      onSaveMemory={props.onSaveBotMemory}
                      onRollbackMemory={props.onRollbackBotMemory}
                      onSaveBotProfile={props.onSaveBotProfile}
                      onDeleteOrResetBot={props.onDeleteOrResetBot}
                      locale={locale}
                      initialSubTab={props.initialBotSubTab}
                    />
                  </div>
                ) : isGlobalGroupChat ? (
                  <div className="flex-1 min-w-0 h-full">
                    <ChatPanel
                      mode={props.chatMode}
                      projectId={GLOBAL_GROUP_PROJECT_ID}
                      threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                      projectName="Global Group Chat"
                      activeDMBotId={props.activeDMBotId}
                      activeSubChatId={props.activeSubChatId}
                      onSelectMode={props.onSelectChatMode}
                      messages={props.messages}
                      activeBots={props.activeBots}
                      activeTasks={props.activeTasks}
                      onClearCompletedTasks={props.onClearCompletedTasks}
                      transport={props.daemonTransport}
                      errorBanner={props.chatError}
                      onDismissError={props.onDismissChatError}
                      hasMoreMessages={props.hasMoreMessages}
                      loadingOlderMessages={props.loadingOlderMessages}
                      onLoadOlderMessages={props.onLoadOlderMessages}
                      approvals={[]}
                      bots={bots}
                      groups={props.groups}
                      slashCommands={props.slashCommands}
                      threadSettings={props.threadSettings}
                      onUpdateThreadSettings={props.onUpdateThreadSettings}
                      onCreateSubChat={props.onCreateSubChat}
                      pendingAttachments={props.pendingAttachments}
                      onAttachFile={props.onAttachFile}
                      onRemoveAttachment={props.onRemoveAttachment}
                      onSendMessage={props.onSendMessage}
                      onStopGeneration={props.onStopGeneration}
                      stopping={props.stoppingGeneration}
                      conversationModel={props.conversationModel}
                      harnessesCatalog={props.harnessesCatalog}
                      switchingModel={props.switchingModel}
                      onSelectConversationModel={props.onSelectConversationModel}
                      onResetConversationModel={props.onResetConversationModel}
                      onRefreshHarnesses={props.onRefreshHarnesses}
                      conversationContext={props.conversationContext}
                      compactingTarget={props.compactingTarget}
                      onCompactConversation={props.onCompactConversation}
                      onPauseThread={props.onPauseThread}
                      onResumeThread={props.onResumeThread}
                      onApproveCard={props.onApproveCard}
                      onDismissCard={props.onDismissCard}
                      onAlwaysAllowCard={props.onAlwaysAllowCard}
                      locale={locale}
                    />
                  </div>
                ) : splitView ? (
                  <div className="grid h-full w-full grid-cols-1 xl:grid-cols-2 divide-x divide-border overflow-hidden">
                    <div className="min-w-0 min-h-0 h-full">
                      <ChatPanel
                        mode={props.chatMode}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                        projectName={activeProject?.name}
                        activeDMBotId={props.activeDMBotId}
                        activeSubChatId={props.activeSubChatId}
                        onSelectMode={props.onSelectChatMode}
                        messages={props.messages}
                        activeBots={props.activeBots}
                        activeTasks={props.activeTasks}
                        onClearCompletedTasks={props.onClearCompletedTasks}
                        transport={props.daemonTransport}
                        errorBanner={props.chatError}
                        onDismissError={props.onDismissChatError}
                        hasMoreMessages={props.hasMoreMessages}
                        loadingOlderMessages={props.loadingOlderMessages}
                        onLoadOlderMessages={props.onLoadOlderMessages}
                        approvals={approvals.filter(
                          (a) =>
                            activeSelection.kind === 'thread' &&
                            (!a.thread_id || a.thread_id === activeSelection.threadId),
                        )}
                        bots={bots}
                        groups={props.groups}
                        slashCommands={props.slashCommands}
                        threadSettings={props.threadSettings}
                        onUpdateThreadSettings={props.onUpdateThreadSettings}
                        onToggleBotInProject={props.onToggleBotInProject}
                        onCreateSubChat={props.onCreateSubChat}
                        pendingAttachments={props.pendingAttachments}
                        onAttachFile={props.onAttachFile}
                        onRemoveAttachment={props.onRemoveAttachment}
                        onSendMessage={props.onSendMessage}
                        onStopGeneration={props.onStopGeneration}
                        stopping={props.stoppingGeneration}
                        conversationModel={props.conversationModel}
                        harnessesCatalog={props.harnessesCatalog}
                        switchingModel={props.switchingModel}
                        onSelectConversationModel={props.onSelectConversationModel}
                        onResetConversationModel={props.onResetConversationModel}
                        onRefreshHarnesses={props.onRefreshHarnesses}
                        conversationContext={props.conversationContext}
                        compactingTarget={props.compactingTarget}
                        onCompactConversation={props.onCompactConversation}
                        onPauseThread={props.onPauseThread}
                        onResumeThread={props.onResumeThread}
                        onApproveCard={props.onApproveCard}
                        onDismissCard={props.onDismissCard}
                        onAlwaysAllowCard={props.onAlwaysAllowCard}
                        locale={locale}
                      />
                    </div>
                    <div className="min-w-0 min-h-0 h-full">
                      {isPluginTab(centerTab) ? (
                        <PluginPanelSlot tabId={centerTab} />
                      ) : centerTab === 'terminal' ? (
                        <TerminalPanel
                          transport={props.daemonTransport}
                          projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                          threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                          worktreeId={
                            activeSelection.kind === 'thread'
                              ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                              : undefined
                          }
                          branch={activeWorktree?.worktree.BranchName}
                          rootPath={activeWorktree?.worktree.CanonicalPath || activeProject?.canonical_path}
                        />
                      ) : centerTab === 'browser' ? (
                        <BrowserPanel
                          transport={props.daemonTransport}
                          projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                          threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                          bots={bots}
                          groups={props.groups}
                          onSendBrowserContext={props.onSendBrowserContext}
                          pendingNavigationRequest={browserNavRequest}
                          onNavigationRequestHandled={() => setBrowserNavRequest(null)}
                        />
                      ) : centerTab === 'notes' ? (
                        <NotesEditorView
                          transport={props.daemonTransport}
                          projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                          threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                          notes={props.notes}
                          initialNoteId={activeNoteId}
                          onOpenFile={handleOpenFile}
                          onLocalCreate={props.onCreateNote}
                          onLocalUpdate={props.onUpdateNote}
                        />
                      ) : centerTab === 'memory' ? (
                        <ProjectMemoryInspectorView
                          transport={props.daemonTransport}
                          projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                          threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                          worktreeId={
                            activeSelection.kind === 'thread'
                              ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                              : undefined
                          }
                          fallbackRecords={props.memoryRecords}
                          onOpenFile={handleOpenFile}
                        />
                      ) : (
                        <FileDiffViewer
                          viewersFor={viewersFor}
                          locale={props.locale}
                          mode={props.editorViewMode}
                          onChangeMode={props.onChangeEditorViewMode}
                          file={props.fileContent}
                          diff={props.fileDiff}
                          transport={props.daemonTransport}
                          projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                          worktreeId={
                            activeSelection.kind === 'thread'
                              ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                              : undefined
                          }
                          openFileTabs={props.openFileTabs}
                          activeFilePath={props.selectedFilePath}
                          jumpRequest={editorJumpRequest}
                          externalCommand={editorExternalCmd}
                          onSelectFile={handleOpenFile}
                          onCloseFileTab={handleCloseFileTab}
                          onCloseOtherTabs={handleCloseOtherTabs}
                        />
                      )}
                    </div>
                  </div>
                ) : (
                  <div className="flex-1 min-w-0 h-full">
                    {centerTab === 'chat' && (
                      <ChatPanel
                        mode={props.chatMode}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                        projectName={activeProject?.name}
                        activeDMBotId={props.activeDMBotId}
                        activeSubChatId={props.activeSubChatId}
                        onSelectMode={props.onSelectChatMode}
                        messages={props.messages}
                        activeBots={props.activeBots}
                        activeTasks={props.activeTasks}
                        onClearCompletedTasks={props.onClearCompletedTasks}
                        transport={props.daemonTransport}
                        errorBanner={props.chatError}
                        onDismissError={props.onDismissChatError}
                        hasMoreMessages={props.hasMoreMessages}
                        loadingOlderMessages={props.loadingOlderMessages}
                        onLoadOlderMessages={props.onLoadOlderMessages}
                        approvals={approvals.filter(
                          (a) =>
                            activeSelection.kind === 'thread' &&
                            (!a.thread_id || a.thread_id === activeSelection.threadId),
                        )}
                        bots={bots}
                        groups={props.groups}
                        slashCommands={props.slashCommands}
                        threadSettings={props.threadSettings}
                        onUpdateThreadSettings={props.onUpdateThreadSettings}
                        onToggleBotInProject={props.onToggleBotInProject}
                        onCreateSubChat={props.onCreateSubChat}
                        pendingAttachments={props.pendingAttachments}
                        onAttachFile={props.onAttachFile}
                        onRemoveAttachment={props.onRemoveAttachment}
                        onSendMessage={props.onSendMessage}
                        onStopGeneration={props.onStopGeneration}
                        stopping={props.stoppingGeneration}
                        conversationModel={props.conversationModel}
                        harnessesCatalog={props.harnessesCatalog}
                        switchingModel={props.switchingModel}
                        onSelectConversationModel={props.onSelectConversationModel}
                        onResetConversationModel={props.onResetConversationModel}
                        onRefreshHarnesses={props.onRefreshHarnesses}
                        conversationContext={props.conversationContext}
                        compactingTarget={props.compactingTarget}
                        onCompactConversation={props.onCompactConversation}
                        onPauseThread={props.onPauseThread}
                        onResumeThread={props.onResumeThread}
                        onApproveCard={props.onApproveCard}
                        onDismissCard={props.onDismissCard}
                        onAlwaysAllowCard={props.onAlwaysAllowCard}
                        locale={locale}
                      />
                    )}
                    {centerTab === 'editor' && (
                      <FileDiffViewer
                        viewersFor={viewersFor}
                        locale={props.locale}
                        mode={props.editorViewMode}
                        onChangeMode={props.onChangeEditorViewMode}
                        file={props.fileContent}
                        diff={props.fileDiff}
                        transport={props.daemonTransport}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        worktreeId={
                          activeSelection.kind === 'thread'
                            ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                            : undefined
                        }
                        openFileTabs={props.openFileTabs}
                        activeFilePath={props.selectedFilePath}
                        jumpRequest={editorJumpRequest}
                        externalCommand={editorExternalCmd}
                        onSelectFile={handleOpenFile}
                        onCloseFileTab={handleCloseFileTab}
                        onCloseOtherTabs={handleCloseOtherTabs}
                      />
                    )}
                    {centerTab === 'notes' && (
                      <NotesEditorView
                        transport={props.daemonTransport}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                        notes={props.notes}
                        initialNoteId={activeNoteId}
                        onOpenFile={handleOpenFile}
                        onLocalCreate={props.onCreateNote}
                        onLocalUpdate={props.onUpdateNote}
                      />
                    )}
                    {centerTab === 'memory' && (
                      <ProjectMemoryInspectorView
                        transport={props.daemonTransport}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                        worktreeId={
                          activeSelection.kind === 'thread'
                            ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                            : undefined
                        }
                        fallbackRecords={props.memoryRecords}
                        onOpenFile={handleOpenFile}
                      />
                    )}
                    {centerTab === 'browser' && (
                      <BrowserPanel
                        transport={props.daemonTransport}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                        bots={bots}
                        groups={props.groups}
                        onSendBrowserContext={props.onSendBrowserContext}
                        pendingNavigationRequest={browserNavRequest}
                        onNavigationRequestHandled={() => setBrowserNavRequest(null)}
                      />
                    )}
                    {isPluginTab(centerTab) &&
                      (isMobile && centerPlugin ? (
                        <div className="flex h-full min-h-0 flex-col">
                          <div className="flex shrink-0 items-center gap-2 border-b border-border bg-panel/60 px-3 py-1 text-xs font-medium">
                            <PluginIcon name={centerPlugin.panel.icon} />
                            <span className="min-w-0 flex-1 truncate">{centerPlugin.panel.title}</span>
                            <Button
                              size="icon-sm"
                              variant="ghost"
                              aria-label={t(locale, 'plugins.panel.back')}
                              onClick={() => layoutDispatch({ type: 'set_center_tab', tab: 'chat' })}
                              className="h-8 w-8"
                            >
                              <X className="h-3.5 w-3.5" />
                            </Button>
                          </div>
                          <div className="min-h-0 flex-1">
                            <PluginPanelSlot tabId={centerTab} />
                          </div>
                        </div>
                      ) : (
                        <PluginPanelSlot tabId={centerTab} />
                      ))}
                    {centerTab === 'terminal' && (
                      <TerminalPanel
                        transport={props.daemonTransport}
                        projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                        threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                        worktreeId={
                          activeSelection.kind === 'thread'
                            ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                            : undefined
                        }
                        branch={activeWorktree?.worktree.BranchName}
                        rootPath={activeWorktree?.worktree.CanonicalPath || activeProject?.canonical_path}
                      />
                    )}
                  </div>
                )}
              </main>

              {/* Zone 4: Collapsible Right Inspector — inline on desktop */}
              {!isMobile && inspectorOpen && activeSelection.kind === 'thread' && !isGlobalGroupChat && (
                <InspectorPanel
                  activeTab={inspectorTab}
                  onSelectTab={(tab) => layoutDispatch({ type: 'set_inspector_tab', tab })}
                  pluginTabs={rightPluginTabs}
                  fileTree={props.fileTree}
                  selectedFilePath={props.selectedFilePath}
                  onSelectFile={handleOpenFile}
                  changes={props.changes}
                  selectedDiffPath={props.selectedDiffPath}
                  onSelectDiffFile={handleOpenDiff}
                  onRefreshFiles={props.onRefreshFiles}
                  onPathRenamed={handlePathRenamed}
                  todos={props.todos}
                  handovers={props.handovers}
                  memoryRecords={props.memoryRecords}
                  onCreateTodo={props.onCreateTodo}
                  onToggleTodo={props.onToggleTodo}
                  onDeleteTodo={props.onDeleteTodo}
                  notes={props.notes}
                  onCreateNote={props.onCreateNote}
                  onUpdateNote={props.onUpdateNote}
                  onOpenNotesEditor={(noteId) => layoutDispatch({ type: 'open_notes', noteId })}
                  onOpenMemoryInspector={() => layoutDispatch({ type: 'open_memory' })}
                  pullRequests={
                    activeSelection.kind === 'thread'
                      ? (prsByProject[activeSelection.projectId] ?? []).filter(
                          (pr) => !pr.ThreadID || pr.ThreadID === activeSelection.threadId,
                        )
                      : []
                  }
                  verifications={props.verifications}
                  crossLinks={props.crossLinks}
                  transport={props.daemonTransport}
                  projectId={activeSelection.kind === 'thread' ? activeSelection.projectId : undefined}
                  threadId={activeSelection.kind === 'thread' ? activeSelection.threadId : undefined}
                  worktreeId={
                    activeSelection.kind === 'thread'
                      ? activeWorktree?.worktree.ID || activeSelection.worktreeId
                      : undefined
                  }
                  bots={bots}
                  onForwardPRToChat={(prompt) => {
                    layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
                    props.onSendMessage(prompt);
                  }}
                  onOpenCredentialsSettings={() => handleOpenSettings('plugins')}
                  locale={locale}
                />
              )}
            </div>
          </>
        )}
      </div>
      </div>

      {/* Mobile Slide-Over Sidebar Drawer (360px PWA) */}
      {isMobile && mobileDrawer === 'sidebar' && (
        <Dialog open onOpenChange={(next) => !next && setMobileDrawer('none')}>
          <DialogContent side="left" size="auto" className="w-[min(86vw,300px)]">
            <div className="flex h-11 items-center justify-between border-b border-border px-3">
              <DialogTitle className="text-xs">Projects, Threads & Bots</DialogTitle>
              <DialogCloseButton label="Close mobile drawer" className="h-9 w-9" />
            </div>
            <div className="min-h-0 flex-1 overflow-hidden">
              <Sidebar
                className="w-full border-r-0"
                projects={projects}
                threadsByProject={threadsByProject}
                worktreesByProject={worktreesByProject}
                prsByProject={prsByProject}
                bots={bots}
                botUnreadCounts={props.botUnreadCounts}
                botLastSnippet={props.botLastSnippet}
                botWorkingIds={props.botWorkingIds}
                threadUnreadCounts={props.threadUnreadCounts}
                threadWorkingKeys={props.threadWorkingKeys}
                activeSelection={activeSelection}
                onSelectThread={(pid, tid, wtId) => {
                  props.onSelectThread(pid, tid, wtId);
                  props.onSelectRailSection('workspace');
                  layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
                  setMobileView('chat');
                  setMobileDrawer('none');
                }}
                onSelectBot={(botId) => {
                  props.onSelectBot(botId, 'home_chat');
                  props.onSelectRailSection('workspace');
                  setMobileView('chat');
                  setMobileDrawer('none');
                }}
                onCreateProject={
                  props.onCreateProject
                    ? () => {
                        setMobileDrawer('none');
                        setCreateProjectOpen(true);
                      }
                    : undefined
                }
                onOpenProjectSettings={
                  props.onLoadProjectSettings && props.onSaveProjectSettings
                    ? (projectId) => {
                        setMobileDrawer('none');
                        setSettingsProjectId(projectId);
                      }
                    : undefined
                }
                onCreateThread={(projectId) => {
                  setMobileDrawer('none');
                  if (props.onCreateChatRoom) {
                    setCreateModalProjectId(projectId);
                  } else {
                    props.onCreateThread?.(projectId);
                  }
                }}
                onArchiveThread={props.onArchiveThread}
                onCreateGroupChat={
                  props.onCreateChatRoom
                    ? () => {
                        setMobileDrawer('none');
                        setCreateModalProjectId(GLOBAL_GROUP_PROJECT_ID);
                      }
                    : undefined
                }
                onManageBots={() => {
                  setMobileDrawer('none');
                  props.onSelectRailSection('workspace');
                  props.onOpenBotsDirectory?.();
                  setMobileView('chat');
                }}
                quota={props.quota}
                quotaWindow={props.quotaWindow}
                onChangeQuotaWindow={props.onChangeQuotaWindow}
                onRefreshQuota={props.onRefreshQuota}
                locale={locale}
              />
            </div>
          </DialogContent>
        </Dialog>
      )}

      {/* Mobile Slide-Over Inspector Drawer (PR Merge, TODOs, Files) */}
      {isMobile && mobileDrawer === 'inspector' && activeSelection.kind === 'thread' && !isGlobalGroupChat && (
        <Dialog open onOpenChange={(next) => !next && setMobileDrawer('none')}>
          <DialogContent side="right" size="auto" className="w-[min(92vw,360px)]">
            <div className="flex h-11 items-center justify-between border-b border-border px-3">
              <DialogTitle className="text-xs">PR Monitor, TODOs & Files</DialogTitle>
              <DialogCloseButton label="Close inspector drawer" className="h-9 w-9" />
            </div>
            <div className="min-h-0 flex-1 overflow-hidden">
              <InspectorPanel
                activeTab={inspectorTab}
                onSelectTab={(tab) =>
                  isPluginTab(tab) ? openMobilePanel(tab) : layoutDispatch({ type: 'set_inspector_tab', tab })
                }
                pluginTabs={rightPluginTabs}
                fileTree={props.fileTree}
                selectedFilePath={props.selectedFilePath}
                onSelectFile={(p) => {
                  handleOpenFile(p);
                  setMobileDrawer('none');
                }}
                changes={props.changes}
                selectedDiffPath={props.selectedDiffPath}
                onSelectDiffFile={(p) => {
                  handleOpenDiff(p);
                  setMobileDrawer('none');
                }}
                onRefreshFiles={props.onRefreshFiles}
                onPathRenamed={handlePathRenamed}
                todos={props.todos}
                handovers={props.handovers}
                memoryRecords={props.memoryRecords}
                onCreateTodo={props.onCreateTodo}
                onToggleTodo={props.onToggleTodo}
                onDeleteTodo={props.onDeleteTodo}
                notes={props.notes}
                onCreateNote={props.onCreateNote}
                onUpdateNote={props.onUpdateNote}
                onOpenNotesEditor={(noteId) => {
                  layoutDispatch({ type: 'open_notes', noteId });
                  setMobileDrawer('none');
                }}
                onOpenMemoryInspector={() => {
                  layoutDispatch({ type: 'open_memory' });
                  setMobileDrawer('none');
                }}
                pullRequests={(prsByProject[activeSelection.projectId] ?? []).filter(
                  (pr) => !pr.ThreadID || pr.ThreadID === activeSelection.threadId,
                )}
                verifications={props.verifications}
                crossLinks={props.crossLinks}
                transport={props.daemonTransport}
                projectId={activeSelection.projectId}
                threadId={activeSelection.threadId}
                worktreeId={activeWorktree?.worktree.ID || activeSelection.worktreeId}
                bots={bots}
                onForwardPRToChat={(prompt) => {
                  layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
                  setMobileDrawer('none');
                  props.onSendMessage(prompt);
                }}
                onOpenCredentialsSettings={() => {
                  setMobileDrawer('none');
                  handleOpenSettings('plugins');
                }}
                locale={locale}
              />
            </div>
          </DialogContent>
        </Dialog>
      )}

      {/* Mobile More Bottom Sheet (PR Monitor, Files, TODOs, Automations, Settings) */}
      {isMobile && mobileDrawer === 'more' && (
        <Dialog open onOpenChange={(next) => !next && setMobileDrawer('none')}>
          <DialogContent side="bottom" size="auto" className="gap-2 p-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
            <div className="flex items-center justify-between pb-1">
              <DialogTitle className="text-xs uppercase tracking-wider text-muted-foreground">More</DialogTitle>
              <DialogCloseButton label="Close more menu" />
            </div>
            <div className="grid grid-cols-2 gap-2 text-xs">
              {hasActiveProjectThread && (
                <>
                  <button
                    type="button"
                    onClick={() => {
                      layoutDispatch({ type: 'set_inspector_tab', tab: 'pr' });
                      setMobileDrawer('inspector');
                    }}
                    className="flex items-center gap-2.5 rounded-xl border border-border/70 bg-card px-3 py-3 text-left font-medium active:bg-accent cursor-pointer"
                  >
                    <GitPullRequest className="h-4 w-4 text-emerald-400 shrink-0" />
                    <span>PR Monitor</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      layoutDispatch({ type: 'set_inspector_tab', tab: 'todo' });
                      setMobileDrawer('inspector');
                    }}
                    className="flex items-center gap-2.5 rounded-xl border border-border/70 bg-card px-3 py-3 text-left font-medium active:bg-accent cursor-pointer"
                  >
                    <ListChecks className="h-4 w-4 text-sky-400 shrink-0" />
                    <span>TODOs & Handover</span>
                  </button>
                  {[...centerPluginTabs, ...rightPluginTabs].map(({ id, panel }) => (
                    <button
                      key={id}
                      type="button"
                      onClick={() => openMobilePanel(id)}
                      className="flex min-w-0 items-center gap-2.5 rounded-xl border border-border/70 bg-card px-3 py-3 text-left font-medium active:bg-accent cursor-pointer"
                    >
                      <PluginIcon name={panel.icon} className="h-4 w-4 shrink-0 text-violet-400" />
                      <span className="truncate">{panel.title}</span>
                    </button>
                  ))}
                </>
              )}
              <button
                type="button"
                onClick={() => {
                  setMobileDrawer('none');
                  props.onSelectRailSection('workspace');
                  props.onOpenBotsDirectory?.();
                  setMobileView('chat');
                }}
                className="flex items-center gap-2.5 rounded-xl border border-border/70 bg-card px-3 py-3 text-left font-medium active:bg-accent cursor-pointer"
              >
                <Bot className="h-4 w-4 text-amber-400 shrink-0" />
                <span>Bots Directory</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  setMobileDrawer('none');
                  props.onSelectRailSection('automations');
                }}
                className="flex items-center gap-2.5 rounded-xl border border-border/70 bg-card px-3 py-3 text-left font-medium active:bg-accent cursor-pointer"
              >
                <Workflow className="h-4 w-4 text-cyan-400 shrink-0" />
                <span>Automations</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  setMobileDrawer('none');
                  handleOpenSettings('remote');
                }}
                className="flex items-center gap-2.5 rounded-xl border border-border/70 bg-card px-3 py-3 text-left font-medium active:bg-accent cursor-pointer"
              >
                <Settings className="h-4 w-4 text-muted-foreground shrink-0" />
                <span>Settings</span>
              </button>
            </div>
          </DialogContent>
        </Dialog>
      )}

      {/* Mobile Bottom Navigation Bar (<768px / 360px PWA — Orca Mobile style) */}
      {isMobile && (
        <nav
          aria-label="Mobile navigation"
          className="flex min-h-[54px] shrink-0 items-center justify-around border-t border-border bg-panel/95 px-1 pt-1 pb-[max(0.35rem,env(safe-area-inset-bottom))]"
        >
          <button
            type="button"
            onClick={() => {
              setMobileDrawer('none');
              props.onSelectRailSection('workspace');
              setMobileView('feed');
            }}
            className={cn(
              'flex flex-col items-center justify-center gap-0.5 px-2.5 py-1 text-[10.5px] cursor-pointer',
              railSection === 'workspace' && mobileView === 'feed' && mobileDrawer === 'none'
                ? 'text-foreground font-semibold'
                : 'text-muted-foreground',
            )}
          >
            <Inbox className="h-4 w-4" />
            <span>Feed</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setMobileDrawer('none');
              props.onSelectRailSection('workspace');
              layoutDispatch({ type: 'set_center_tab', tab: 'chat' });
              setMobileView('chat');
            }}
            className={cn(
              'flex flex-col items-center justify-center gap-0.5 px-2.5 py-1 text-[10.5px] cursor-pointer',
              railSection === 'workspace' && mobileView === 'chat' && mobileDrawer === 'none'
                ? 'text-foreground font-semibold'
                : 'text-muted-foreground',
            )}
          >
            <MessageSquare className="h-4 w-4" />
            <span>Chat</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setMobileDrawer('none');
              props.onSelectRailSection('notifications');
            }}
            className={cn(
              'relative flex flex-col items-center justify-center gap-0.5 px-2.5 py-1 text-[10.5px] cursor-pointer',
              railSection === 'notifications' && mobileDrawer === 'none'
                ? 'text-foreground font-semibold'
                : 'text-muted-foreground',
            )}
          >
            <Bell className="h-4 w-4" />
            <span>Approvals</span>
            {pendingApprovalsCount > 0 && (
              <span className="absolute right-0.5 top-0 flex h-4 min-w-4 items-center justify-center rounded-full bg-amber-500 px-1 text-[9px] font-bold text-black">
                {pendingApprovalsCount}
              </span>
            )}
          </button>
          <button
            type="button"
            onClick={() => {
              setMobileDrawer('none');
              props.onSelectRailSection('kanban');
            }}
            className={cn(
              'flex flex-col items-center justify-center gap-0.5 px-2.5 py-1 text-[10.5px] cursor-pointer',
              railSection === 'kanban' && mobileDrawer === 'none'
                ? 'text-foreground font-semibold'
                : 'text-muted-foreground',
            )}
          >
            <KanbanSquare className="h-4 w-4" />
            <span>Board</span>
          </button>
          <button
            type="button"
            onClick={() => setMobileDrawer((cur) => (cur === 'more' ? 'none' : 'more'))}
            className={cn(
              'flex flex-col items-center justify-center gap-0.5 px-2.5 py-1 text-[10.5px] cursor-pointer',
              mobileDrawer === 'more' || mobileDrawer === 'inspector'
                ? 'text-foreground font-semibold'
                : 'text-muted-foreground',
            )}
          >
            <MoreHorizontal className="h-4 w-4" />
            <span>More</span>
          </button>
        </nav>
      )}

      {/* Quick Open File Palette (⌘P) */}
      <QuickOpenModal
        open={quickOpenOpen}
        onOpenChange={setQuickOpenOpen}
        transport={props.daemonTransport}
        projectId={activeProjectId}
        worktreeId={activeWorktreeId}
        openTabs={props.openFileTabs}
        recentFiles={recentFiles}
        onSelectFile={(path, line) => handleOpenFile(path, line)}
      />

      {/* Create Project Modal */}
      {props.onCreateProject && (
        <CreateProjectModal
          open={createProjectOpen}
          bots={bots}
          onClose={() => setCreateProjectOpen(false)}
          onCreate={props.onCreateProject}
          chatDefaults={props.chatDefaults}
          locale={locale}
        />
      )}

      {/* Existing Project Settings Modal (General, Bots, PM Mapping) */}
      {props.onLoadProjectSettings && props.onSaveProjectSettings && (
        <ProjectSettingsModal
          open={Boolean(settingsProjectId)}
          entry={projects.find((p) => p.project.id === settingsProjectId) ?? null}
          bots={bots}
          transport={props.daemonTransport}
          onClose={() => setSettingsProjectId(null)}
          onLoadSettings={props.onLoadProjectSettings}
          onSave={props.onSaveProjectSettings}
          onUnregisterProject={props.onUnregisterProject}
        />
      )}

      {/* Create Group Chat / Project Thread Modal */}
      {props.onCreateChatRoom && createModalProjectId && (
        <CreateChatModal
          open={Boolean(createModalProjectId)}
          projectId={createModalProjectId}
          projectName={
            createModalProjectId === GLOBAL_GROUP_PROJECT_ID
              ? 'Global'
              : projects.find((p) => p.project.id === createModalProjectId)?.project.name
          }
          bots={bots}
          onClose={() => setCreateModalProjectId(null)}
          onCreate={props.onCreateChatRoom}
          chatDefaults={props.chatDefaults}
          locale={locale}
        />
      )}

      <NewsAfterUpdate transport={props.updatesTransport} busy={pendingApprovalsCount > 0} locale={locale} />

      {/* Global Orca-style Bottom Usage Bar + Resource Monitor & Active PTYs (desktop) */}
      {!isMobile && (
        <UsageStatusBar
          quota={props.quota}
          windowKind={props.quotaWindow}
          onChangeWindow={props.onChangeQuotaWindow}
          onRefresh={props.onRefreshQuota}
          wsState={wsState}
          wsCursor={props.wsCursor}
          activeBranch={activeWorktree?.worktree.BranchName}
          onOpenSettings={handleOpenSettings}
          rightSlot={
            <div className="flex items-center gap-1.5">
              <ResourceMonitorPopover
                transport={props.daemonTransport}
                fallbackPTYCount={props.health?.active_pty_count ?? 0}
                onJumpToTerminal={(pty) => {
                  if (pty.project_id) {
                    const targetThreadId =
                      pty.thread_id || threadsByProject[pty.project_id]?.[0]?.id;
                    if (targetThreadId) {
                      props.onSelectThread(pty.project_id, targetThreadId, pty.worktree_id);
                    }
                  }
                  if (railSection !== 'workspace') {
                    props.onSelectRailSection('workspace');
                  }
                  layoutDispatch({ type: 'set_center_tab', tab: 'terminal' });
                }}
                onOpenProjectWorktrees={(projectId) => setSettingsProjectId(projectId)}
              />
              <KeepAwakePopover transport={props.daemonTransport} />
              <UpdateIndicator transport={props.updatesTransport} version={props.health?.version} locale={locale} />
            </div>
          }
        />
      )}
    </div>
    </PluginWorkbench>
    </LinkActionsProvider>
  );
}
