import type { ReactNode } from 'react';
import { readFileInput, type PluginFile } from '../lib/fileInput';
import type { PluginRenderer } from '../model/contributedPanels';
import { PluginPanelHost } from './PluginPanelHost';
import { usePluginWorkbench } from './PluginWorkbench';

export interface PluginFileViewProps {
  renderer: PluginRenderer;
  file: PluginFile;
  /** Changes when the content of the file changed. */
  version?: string;
  onResize?: (height: number) => void;
  /** Another way to the file, for when it can't be shown here. */
  fallback?: ReactNode;
}

/** A file, shown by a renderer of a plugin. */
export function PluginFileView({ renderer, file, version, onResize, fallback }: PluginFileViewProps) {
  const { transport, locale, projectId, worktreeId, onOpenSettings, onCompose } = usePluginWorkbench();
  const { plugin, renderer: contribution } = renderer;
  return (
    <PluginPanelHost
      key={[plugin.id, contribution.id, file.source, file.source === 'project' ? file.path : file.id].join('|')}
      transport={transport}
      plugin={plugin}
      target={{
        kind: 'renderer',
        id: contribution.id,
        title: contribution.title,
        path: file.source === 'project' ? file.path : undefined,
        loadInput: (api) => readFileInput(file, contribution, api, transport!),
      }}
      inputVersion={version}
      projectId={projectId}
      worktreeId={worktreeId}
      locale={locale}
      visible
      onCompose={onCompose}
      onResize={onResize}
      onOpenSettings={onOpenSettings}
      fallback={fallback}
    />
  );
}
