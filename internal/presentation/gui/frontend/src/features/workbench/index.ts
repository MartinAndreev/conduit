export { createWorkbenchClient, type WorkbenchClient } from './api/client';
export {
  useCoreSnapshotQuery,
  useThreadContextQuery,
  useBotHomeContextQuery,
} from './api/useWorkbenchQueries';
export { useWorkbenchMutations } from './api/useWorkbenchMutations';
export { useWorkbenchLayout, workbenchLayoutReducer } from './hooks/useWorkbenchLayout';
export {
  useWorkbenchNavigation,
  workbenchNavReducer,
  initialWorkbenchNavState,
  type ActiveWorkbenchSelection,
} from './hooks/useWorkbenchNavigation';
export { useSidebarState } from './hooks/useSidebarState';
export { WorkbenchShell, type WorkbenchShellProps } from './components/WorkbenchShell';
export { ActivityRail } from './components/ActivityRail';
export { Sidebar } from './components/Sidebar';
export { CreateProjectModal, type CreateProjectModalInput } from './components/CreateProjectModal';
export { BrowserPlaceholder, RailSectionPlaceholder } from './components/PlaceholderViews';
