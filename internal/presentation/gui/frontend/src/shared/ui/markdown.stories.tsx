import type { Meta, StoryObj } from '@storybook/react';
import { Markdown } from './markdown';

const sample = [
  '# Title',
  '## Section',
  '### Detail',
  'Text with **bold**, *italic*, ~~gone~~, `code` and a [link](https://example.com).',
  '',
  '> A quote',
  '',
  '- first',
  '- [x] done',
  '- [ ] open',
  '',
  '1. one',
  '2. two',
  '',
  '| Name | Score |',
  '|---|---:|',
  '| Go | 8.5 |',
  '',
  '```ts',
  'const ok = true;',
  '```',
  '',
  '<b>raw HTML stays text</b>',
].join('\n');

const meta: Meta<typeof Markdown> = { title: 'UI Kit / Markdown', component: Markdown, tags: ['autodocs'] };
export default meta;

export const Message: StoryObj<typeof Markdown> = {
  render: () => <Markdown className="w-96 p-6" content={sample} onOpenLink={() => {}} />,
};

export const Document: StoryObj<typeof Markdown> = {
  render: () => <Markdown className="w-96 p-6" variant="document" content={sample} onOpenLink={() => {}} />,
};
