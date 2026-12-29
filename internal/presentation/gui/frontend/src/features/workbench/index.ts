export { createWorkbenchClient, type WorkbenchClient } from './api/client';
export {
  useCoreSnapshotQuery,
  useThreadContextQuery,
  useBotHomeContextQuery,
} from './api/useWorkbenchQueries';
export { keptWorktreesNotice } from './model/archivedThread';
export { useWorkbenchMutations } from './api/useWorkbenchMutations';
export { useWorkbenchLayout, workbenchLayoutReducer } from './hooks/useWorkbenchLayout';
export {
  useWorkbenchNavigation,
  workbenchNavReducer,
  initialWorkbenchNavState,
  LAST_SELECTION_STORAGE_KEY,
  isActiveThread,
  loadLastWorkbenchSelection,
  saveLastWorkbenchSelection,
  clearLastWorkbenchSelection,
  pickSmartInitialSelection,
  type ActiveWorkbenchSelection,
  type PersistedChatSelection,
} from './hooks/useWorkbenchNavigation';
export { useSidebarState } from './hooks/useSidebarState';
export { WorkbenchShell, type WorkbenchShellProps } from './components/WorkbenchShell';
export { ActivityRail } from './components/ActivityRail';
export { Sidebar } from './components/Sidebar';
export { CreateProjectModal, type CreateProjectModalInput } from './components/CreateProjectModal';
export { BrowserPlaceholder, RailSectionPlaceholder } from './components/PlaceholderViews';
