import type { Meta, StoryObj } from '@storybook/react';
import { CrashScreen } from './crash-screen';

const meta: Meta<typeof CrashScreen> = {
  title: 'UI Kit / CrashScreen',
  component: CrashScreen,
  args: { locale: 'en', error: new TypeError("Cannot read properties of undefined (reading 'panels')"), onReload: () => {} },
};

export default meta;
type Story = StoryObj<typeof CrashScreen>;

export const Default: Story = {};
export const Bulgarian: Story = { args: { locale: 'bg' } };
