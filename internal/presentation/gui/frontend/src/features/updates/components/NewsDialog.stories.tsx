import type { Meta, StoryObj } from '@storybook/react';
import { news } from '../news';
import { NewsDialog } from './NewsDialog';

const meta: Meta<typeof NewsDialog> = {
  title: 'Updates / NewsDialog',
  component: NewsDialog,
  args: { open: true, onClose: () => {}, news, locale: 'en' },
};

export default meta;
type Story = StoryObj<typeof NewsDialog>;

export const Newest: Story = {};
export const SkippedVersions: Story = { args: { skipped: ['0.11.0', '0.10.0'] } };
export const OneItem: Story = { args: { news: { ...news, items: news.items.slice(0, 1) } } };
export const Bulgarian: Story = { args: { locale: 'bg' } };
