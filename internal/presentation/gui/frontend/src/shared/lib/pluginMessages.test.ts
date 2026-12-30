import { expect, it, vi } from 'vitest';
import { deliverPluginPanelMessage, onPluginPanelMessage, pluginOfAuthor, readPluginNotification } from './pluginMessages';

it('gives messages to who listens, until they stop', () => {
  const listener = vi.fn();
  const stop = onPluginPanelMessage(listener);
  const payload = { plugin_id: 'a.b', name: 'progress', data: 1 };
  deliverPluginPanelMessage({ kind: 'plugin.panel_message', payload });
  deliverPluginPanelMessage({ kind: 'plugin.panel_message', payload: {} });
  deliverPluginPanelMessage({ kind: 'plugin.updated', payload });
  stop();
  deliverPluginPanelMessage({ kind: 'plugin.panel_message', payload });
  expect(listener.mock.calls).toEqual([[payload]]);
});

it('reads only notifications of plugins', () => {
  const payload = { plugin_id: 'a.b', plugin_name: 'B', title: 'Done', text: '', level: 'info' };
  expect(readPluginNotification({ kind: 'plugin.notification', payload })).toEqual(payload);
  expect(readPluginNotification({ kind: 'plugin.notification', payload: {} })).toBeNull();
  expect(readPluginNotification({ kind: 'notification.created', payload })).toBeNull();
});

it('knows the messages of plugins by their author', () => {
  expect(pluginOfAuthor('plugin:a.b')).toBe('a.b');
  expect(pluginOfAuthor('conduit')).toBeNull();
});
