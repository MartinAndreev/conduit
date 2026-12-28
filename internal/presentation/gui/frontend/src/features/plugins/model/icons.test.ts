import { expect, it } from 'vitest';
import names from '@panelui/icons.json';
import { PLUGIN_ICON_NAMES } from './icons';

it('has the icons that the documentation promises to authors', () => {
  expect([...names].sort()).toEqual([...PLUGIN_ICON_NAMES].sort());
});
