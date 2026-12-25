import type { Meta, StoryObj } from '@storybook/react';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { ModelSwitcherPopover } from './ModelSwitcherPopover';
import type { HarnessCatalogItemDTO } from '@/shared/api/types';

const SAMPLE_CATALOG: HarnessCatalogItemDTO[] = [
  {
    id: 'claude',
    label: 'Claude Code',
    installed: true,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'max'],
    models: [
      { id: 'claude-opus-4-6', label: 'Claude Opus 4.6' },
      { id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6' },
      { id: 'claude-haiku-4-5', label: 'Claude Haiku 4.5' },
    ],
  },
  {
    id: 'codex',
    label: 'Codex',
    installed: true,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [
      { id: 'gpt-5.4', label: 'GPT-5.4' },
      { id: 'gpt-5.3-codex', label: 'GPT-5.3 Codex' },
    ],
  },
  {
    id: 'antigravity',
    label: 'Antigravity',
    installed: true,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [
      { id: 'gemini-3-pro', label: 'Gemini 3 Pro' },
      { id: 'gemini-3-flash', label: 'Gemini 3 Flash' },
    ],
  },
];

const meta: Meta<typeof ModelSwitcherPopover> = {
  title: 'Chat/ModelSwitcherPopover',
  component: ModelSwitcherPopover,
  decorators: [
    (Story) => (
      <TooltipProvider>
        <div className="flex min-h-[380px] items-end p-8 bg-background">
          <Story />
        </div>
      </TooltipProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof ModelSwitcherPopover>;

export const DefaultBotModel: Story = {
  args: {
    active: { harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'high' },
    defaultModel: { harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'high' },
    overridden: false,
    harnessesCatalog: SAMPLE_CATALOG,
    onSelectModel: () => {},
    onRefreshHarnesses: () => {},
  },
};

export const ConversationOverride: Story = {
  args: {
    active: { harness_id: 'codex', model_id: 'gpt-5.3-codex', variant: 'xhigh' },
    defaultModel: { harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'medium' },
    overridden: true,
    harnessesCatalog: SAMPLE_CATALOG,
    onSelectModel: () => {},
    onResetModel: () => {},
    onRefreshHarnesses: () => {},
  },
};
