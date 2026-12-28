import type { DaemonTransport } from '@/shared/api/http';
import type { PluginRendererDTO } from '@/shared/api/types';
import type { PanelFileDTO, PanelSessionApi } from '../api/panelSessions';
import type { PanelInput } from '../model/panelMessages';

export type PluginFile =
  | { source: 'project'; path: string; name: string }
  | { source: 'attachment'; id: string; name: string };

function bytesOf(base64: string): ArrayBuffer {
  return Uint8Array.from(atob(base64), (char) => char.charCodeAt(0)).buffer;
}

/** Reads a file for a renderer. A project file goes through the session, so the daemon decides if it may be read. */
export async function readFileInput(
  file: PluginFile,
  renderer: PluginRendererDTO,
  api: PanelSessionApi,
  transport: DaemonTransport,
): Promise<PanelInput> {
  const { name } = file;
  if (file.source === 'attachment') {
    const blob = await transport.fetchBlob(`/api/v1/attachments/${encodeURIComponent(file.id)}`);
    const common = { source: file.source, path: name, name, size: blob.size };
    return renderer.binary
      ? { ...common, encoding: 'binary', content: await blob.arrayBuffer() }
      : { ...common, encoding: 'utf8', content: await blob.text() };
  }
  const { content, size } = await api.call<PanelFileDTO>('files.read', {
    path: file.path,
    encoding: renderer.binary ? 'base64' : 'utf8',
  });
  const common = { source: file.source, path: file.path, name, size };
  return renderer.binary
    ? { ...common, encoding: 'binary', content: bytesOf(content) }
    : { ...common, encoding: 'utf8', content };
}
