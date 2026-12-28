import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Dialog, DialogContent, DialogTitle } from './dialog';
import { SearchableSelect, type SearchableOption } from './searchable-select';

const meta: Meta = { title: 'UI Kit / Searchable select', tags: ['autodocs'] };
export default meta;

const MODELS: SearchableOption[] = Array.from({ length: 24 }, (_, i) => ({
  value: `model-${i + 1}`,
  label: `Model ${i + 1}`,
  sublabel: `provider/model-${i + 1}`,
}));

function Example({ options, label }: { options: SearchableOption[]; label: string }) {
  const [value, setValue] = useState(options[1].value);
  return <SearchableSelect ariaLabel={label} value={value} onValueChange={setValue} options={options} />;
}

export const Default: StoryObj = {
  render: () => (
    <div className="grid max-w-xl grid-cols-2 gap-4 p-6">
      <Example label="Model" options={MODELS} />
      <Example label="Short list" options={MODELS.slice(0, 4)} />
    </div>
  ),
};

/** The list is not cut off by the dialog, and Escape closes only the list. */
export const InDialog: StoryObj = {
  render: () => (
    <Dialog defaultOpen>
      <DialogContent size="sm" aria-describedby={undefined} className="gap-3 p-5">
        <DialogTitle>New card</DialogTitle>
        <Example label="Model" options={MODELS} />
      </DialogContent>
    </Dialog>
  ),
};
