import { useCallback } from 'react';
import type { FileViewer } from '@/features/editor';
import { findRenderers, PluginFileView } from '@/features/plugins';
import type { FileContentDTO, PluginRuntimeSnapshotDTO } from '@/shared/api/types';

/** The renderers of the plugins, as viewers for the files that are opened in the editor. */
export function useFileViewers(plugins: PluginRuntimeSnapshotDTO[]) {
  return useCallback(
    (file: FileContentDTO): FileViewer[] =>
      findRenderers(plugins, file.name || file.path).map((renderer) => ({
        id: `${renderer.plugin.id}/${renderer.renderer.id}`,
        title: renderer.renderer.title,
        render: ({ fallback }) => (
          <PluginFileView
            renderer={renderer}
            file={{ source: 'project', path: file.path, name: file.name || file.path }}
            version={file.mod_time}
            fallback={fallback}
          />
        ),
      })),
    [plugins],
  );
}
