export { createEditorQueries } from './api/queries';
export { createEditorCommands } from './api/commands';
export { setPluginLanguages, type PluginLanguage } from './plugins/registry';
export {
  useCodeEditor,
  codeEditorReducer,
  initialCodeEditorState,
} from './hooks/useCodeEditor';
export { CodeMirrorEditor, type CodeMirrorEditorProps } from './components/CodeMirrorEditor';
export { EditorTabBar, type EditorTabBarProps } from './components/EditorTabBar';
export { FileDiffViewer, type FileDiffViewerProps } from './components/FileDiffViewer';
