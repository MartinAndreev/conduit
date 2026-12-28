export { createBrowserQueries } from './api/queries';
export { createBrowserCommands, type CreateBrowserTabPayload } from './api/commands';
export {
  useBrowserWorkspace,
  browserWorkspaceReducer,
  initialBrowserWorkspaceUIState,
  VIEWPORT_PRESETS,
  type BrowserWorkspaceUIState,
  type BrowserWorkspaceUIAction,
  type BrowserAnnotationDraft,
  type BrowserDrawerTab,
  type BrowserViewportPreset,
} from './hooks/useBrowserWorkspace';
export {
  useAnnotationComposer,
  annotationComposerReducer,
  initialAnnotationComposerState,
  extractInlineMentionCandidates,
  applyInlineMention,
  type AnnotationComposerState,
  type AnnotationComposerAction,
} from './hooks/useAnnotationComposer';
export {
  formatAnnotationChatMessage,
  renderAnnotatedScreenshotPNG,
  type NormalizedCropRect,
} from './lib/annotationPacket';
export { AnnotationComposerModal, type AnnotationComposerModalProps } from './components/AnnotationComposerModal';
export { BrowserPanel, type BrowserPanelProps } from './components/BrowserPanel';
