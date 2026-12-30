// What the processes of plugins send while the app is open. The daemon keeps none of it.

import type { DaemonEnvelope } from '@/shared/api/types';

/** The plugin that wrote a message, from its author. Its text is not one of Conduit. */
export function pluginOfAuthor(authorId: string): string | null {
  return authorId.startsWith('plugin:') ? authorId.slice('plugin:'.length) : null;
}

export interface PluginPanelMessage {
  plugin_id: string;
  name: string;
  data: unknown;
}

export interface PluginNotification {
  plugin_id: string;
  plugin_name: string;
  title: string;
  text: string;
  level: 'info' | 'warning';
}

const listeners = new Set<(message: PluginPanelMessage) => void>();

export function onPluginPanelMessage(listener: (message: PluginPanelMessage) => void): () => void {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** True for events that change nothing in the daemon, so that nothing has to be loaded again. */
export function isPluginMessage(kind: string): boolean {
  return kind === 'plugin.panel_message' || kind === 'plugin.notification';
}

/** Gives a message to the open panels. An event that comes again after a break has no payload. */
export function deliverPluginPanelMessage({ kind, payload }: Pick<DaemonEnvelope, 'kind' | 'payload'>): void {
  if (kind !== 'plugin.panel_message' || typeof payload?.name !== 'string') return;
  const message = payload as unknown as PluginPanelMessage;
  [...listeners].forEach((listener) => listener(message));
}

export function readPluginNotification({ kind, payload }: Pick<DaemonEnvelope, 'kind' | 'payload'>): PluginNotification | null {
  if (kind !== 'plugin.notification' || typeof payload?.title !== 'string') return null;
  return payload as unknown as PluginNotification;
}
