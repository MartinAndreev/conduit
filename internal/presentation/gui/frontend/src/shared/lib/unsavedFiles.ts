import { useSyncExternalStore } from 'react';

/** Files with changes that are only in this window, by the editor that has them. */
const byEditor = new Map<string, string[]>();
const listeners = new Set<() => void>();
let files: string[] = [];

export function setUnsavedFiles(editor: string, paths: string[]): void {
  if (paths.length > 0) byEditor.set(editor, paths);
  else byEditor.delete(editor);
  const next = [...new Set([...byEditor.values()].flat())].sort();
  if (next.join('\n') === files.join('\n')) return;
  if (next.length > 0 !== files.length > 0) {
    // The window has to know it before an update asks it to close.
    void window.go?.main?.App?.SetUnsavedFiles?.(next.length > 0);
  }
  files = next;
  listeners.forEach((listener) => listener());
}

export function getUnsavedFiles(): string[] {
  return files;
}

function onUnsavedFilesChange(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useUnsavedFiles(): string[] {
  return useSyncExternalStore(onUnsavedFilesChange, getUnsavedFiles);
}
