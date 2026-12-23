import { useEffect, useReducer } from 'react';
import type { CenterTab, InspectorTab, SettingsSectionId } from '@/shared/api/types';

export interface WorkbenchLayoutState {
  sidebarOpen: boolean;
  inspectorOpen: boolean;
  centerTab: CenterTab;
  splitView: boolean;
  inspectorTab: InspectorTab;
  settingsSection: SettingsSectionId;
  activeNoteId: string | null;
}

export type WorkbenchLayoutAction =
  | { type: 'toggle_sidebar' }
  | { type: 'toggle_inspector' }
  | { type: 'toggle_split_view' }
  | { type: 'set_center_tab'; tab: CenterTab }
  | { type: 'set_inspector_tab'; tab: InspectorTab }
  | { type: 'set_settings_section'; section: SettingsSectionId }
  | { type: 'open_editor_if_single' }
  | { type: 'open_notes'; noteId?: string | null }
  | { type: 'open_memory' }
  | { type: 'apply_responsive_width'; width: number };

export function workbenchLayoutReducer(
  state: WorkbenchLayoutState,
  action: WorkbenchLayoutAction,
): WorkbenchLayoutState {
  switch (action.type) {
    case 'toggle_sidebar':
      return { ...state, sidebarOpen: !state.sidebarOpen };
    case 'toggle_inspector':
      return { ...state, inspectorOpen: !state.inspectorOpen };
    case 'toggle_split_view':
      return { ...state, splitView: !state.splitView };
    case 'set_center_tab':
      return { ...state, centerTab: action.tab };
    case 'set_inspector_tab':
      return { ...state, inspectorTab: action.tab };
    case 'set_settings_section':
      return { ...state, settingsSection: action.section };
    case 'open_editor_if_single':
      return state.splitView ? state : { ...state, centerTab: 'editor' };
    case 'open_notes':
      return {
        ...state,
        centerTab: 'notes',
        activeNoteId: action.noteId ?? state.activeNoteId,
      };
    case 'open_memory':
      return { ...state, centerTab: 'memory' };
    case 'apply_responsive_width': {
      let next = state;
      if (action.width < 980 && (next.inspectorOpen || next.splitView)) {
        next = { ...next, inspectorOpen: false, splitView: false };
      }
      if (action.width < 760 && next.sidebarOpen) {
        next = { ...next, sidebarOpen: false };
      }
      return next;
    }
    default:
      return state;
  }
}

export interface UseWorkbenchLayoutOptions {
  initialSidebarOpen?: boolean;
  initialInspectorOpen?: boolean;
  initialCenterTab?: CenterTab;
  initialSplitView?: boolean;
  initialInspectorTab?: InspectorTab;
  initialSettingsSection?: SettingsSectionId;
}

export function useWorkbenchLayout(options: UseWorkbenchLayoutOptions) {
  const [state, dispatch] = useReducer(workbenchLayoutReducer, {
    sidebarOpen: options.initialSidebarOpen ?? true,
    inspectorOpen: options.initialInspectorOpen ?? true,
    centerTab: options.initialCenterTab ?? 'chat',
    splitView: options.initialSplitView ?? false,
    inspectorTab: options.initialInspectorTab ?? 'files',
    settingsSection: options.initialSettingsSection ?? 'general',
    activeNoteId: null,
  });

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const handleResize = () => dispatch({ type: 'apply_responsive_width', width: window.innerWidth });
    window.addEventListener('resize', handleResize);
    return () => window.removeEventListener('resize', handleResize);
  }, []);

  return { state, dispatch };
}
