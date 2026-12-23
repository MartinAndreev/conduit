import type { Meta, StoryObj } from '@storybook/react';
import { mockBots, mockGroups } from '@/shared/test/mock-data';
import { AnnotationComposerModal } from './AnnotationComposerModal';

const samplePNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

const meta: Meta<typeof AnnotationComposerModal> = {
  title: 'Browser / AnnotationComposerModal',
  component: AnnotationComposerModal,
  args: {
    url: 'http://localhost:5173/checkout',
    viewportWidth: 1280,
    viewportHeight: 800,
    screenshotBase64: samplePNG,
    bots: mockBots,
    groups: mockGroups,
    canSendToChat: true,
    onSendToChat: () => {},
    onClose: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof AnnotationComposerModal>;

export const ElementPinMode: Story = {
  args: {
    mode: 'element',
    inspection: {
      url: 'http://localhost:5173/checkout',
      title: 'Checkout',
      tag_name: 'button',
      selector: 'form > button[data-testid="pay-now"]',
      dom_path: 'main > form > button[data-testid="pay-now"]',
      html_snippet: '<button data-testid="pay-now" class="btn-primary">Pay $42.00</button>',
      computed_styles: {
        display: 'inline-flex',
        color: 'rgb(255, 255, 255)',
        backgroundColor: 'rgb(139, 82, 245)',
        padding: '8px 16px',
      },
      rect: { x: 420, y: 310, width: 160, height: 40 },
      pin_x: 500,
      pin_y: 330,
      viewport_width: 1280,
      viewport_height: 800,
    },
    consoleEntries: [
      { seq: 1, level: 'error', text: 'Uncaught TypeError: cannot read stripeToken', timestamp: '' },
    ],
    networkEntries: [
      { seq: 1, request_id: 'req-1', method: 'POST', url: '/api/v1/checkout', status: 422, timestamp: '' },
    ],
  },
};

export const NoActiveThreadGated: Story = {
  args: {
    mode: 'screenshot',
    canSendToChat: false,
  },
};
