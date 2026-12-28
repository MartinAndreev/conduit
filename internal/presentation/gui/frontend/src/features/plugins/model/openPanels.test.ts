import { describe, expect, it } from 'vitest';
import { panelsPlugin } from '@/shared/test/fake-panels';
import { findPluginTab, findRenderers, findUnusableRenderer, pluginTabs } from './contributedPanels';
import { NO_OPEN_PANELS, openPanelKey, updateOpenPanels, type OpenPanel, type OpenPanels } from './openPanels';

const panel = (name: string): OpenPanel => ({ key: openPanelKey(`plugin:a/${name}`, 'p1'), tabId: `plugin:a/${name}`, projectId: 'p1' });
const names = (state: OpenPanels) => state.panels.map((item) => item.tabId.split('/')[1]).join('');

describe('updateOpenPanels', () => {
  const all = () => true;

  it('closes the hidden panel that was shown the longest time ago and never moves the others', () => {
    let state = NO_OPEN_PANELS;
    for (const name of ['a', 'b', 'c', 'a', 'd']) state = updateOpenPanels(state, [panel(name)], 3, all);
    expect(names(state)).toBe('acd');
  });

  it('keeps everything that is shown, also over the limit', () => {
    expect(names(updateOpenPanels(NO_OPEN_PANELS, [panel('a'), panel('b')], 1, all))).toBe('ab');
  });

  it('closes hidden panels of a plugin that is gone, and gives back the same state when nothing changed', () => {
    const two = updateOpenPanels(updateOpenPanels(NO_OPEN_PANELS, [panel('a')], 3, all), [panel('b')], 3, all);
    expect(updateOpenPanels(two, [panel('b')], 3, all)).toBe(two);
    expect(names(updateOpenPanels(two, [panel('b')], 3, () => false))).toBe('b');
  });

  it('runs the same tab apart for each project', () => {
    const other = { ...panel('a'), key: openPanelKey('plugin:a/a', 'p2'), projectId: 'p2' };
    expect(updateOpenPanels(updateOpenPanels(NO_OPEN_PANELS, [panel('a')], 3, all), [other], 3, all).panels).toHaveLength(2);
  });
});

describe('contributed panels', () => {
  const off = { ...panelsPlugin, enabled: false };
  const waiting = { ...panelsPlugin, trusted: false };

  it('gives tabs only for plugins that are turned on and approved', () => {
    expect(pluginTabs([panelsPlugin], 'center').map((tab) => tab.id)).toEqual([
      'plugin:acme.database/database',
      'plugin:acme.database/cube',
    ]);
    expect(pluginTabs([off, waiting], 'center')).toEqual([]);
  });

  it('keeps the open tab of a plugin that was turned off, so that it can say why it is empty', () => {
    expect(pluginTabs([off], 'center', 'plugin:acme.database/cube')).toHaveLength(1);
    expect(findPluginTab([off], 'plugin:acme.database/actions')?.panel.title).toBe('Actions');
    expect(findPluginTab([], 'plugin:acme.database/actions')).toBeUndefined();
  });

  it('finds a renderer by the end of the file name', () => {
    expect(findRenderers([panelsPlugin], 'Gear.STL')).toHaveLength(1);
    expect(findRenderers([panelsPlugin], 'gear.txt', 'model3d')).toHaveLength(0);
    expect(findRenderers([off], 'gear.stl')).toHaveLength(0);
    expect(findUnusableRenderer([off], 'gear.stl')?.plugin).toBe(off);
  });
});
