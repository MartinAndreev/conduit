export { createEditorQueries } from './api/queries';
export { createEditorCommands } from './api/commands';
export { setPluginLanguages, setPluginServers, type PluginLanguage } from './plugins/registry';
export {
  useCodeEditor,
  codeEditorReducer,
  initialCodeEditorState,
} from './hooks/useCodeEditor';
export { CodeMirrorEditor, type CodeMirrorEditorProps } from './components/CodeMirrorEditor';
export { EditorTabBar, type EditorTabBarProps } from './components/EditorTabBar';
export {
  FileDiffViewer,
  type FileDiffViewerProps,
  type FileViewer,
  type EditorExternalCommand,
} from './components/FileDiffViewer';
export { QuickOpenModal, type QuickOpenModalProps } from './components/QuickOpenModal';
export { EditorStatusBar, type EditorStatusBarProps } from './components/EditorStatusBar';
export {
  detectDocumentMeta,
  fuzzyScorePath,
  evictCachedEditorTab,
  evictCachedEditorScope,
} from './lib/editorCache';
