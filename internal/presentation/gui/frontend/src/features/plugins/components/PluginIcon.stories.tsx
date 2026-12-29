import type { Meta, StoryObj } from '@storybook/react';
import { PLUGIN_ICON_NAMES } from '../model/icons';
import { PluginIcon } from './PluginIcon';

const meta: Meta<typeof PluginIcon> = { title: 'Plugins / Icons', component: PluginIcon };
export default meta;

export const All: StoryObj<typeof PluginIcon> = {
  render: () => (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(150px,1fr))] gap-2 p-4 text-[11px]">
      {[...PLUGIN_ICON_NAMES, 'not-an-icon'].map((name) => (
        <span key={name} className="flex items-center gap-2">
          <PluginIcon name={name} />
          {name}
        </span>
      ))}
    </div>
  ),
};
