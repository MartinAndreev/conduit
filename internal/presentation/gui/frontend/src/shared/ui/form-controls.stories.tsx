import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Checkbox } from './checkbox';
import { Field } from './field';
import { Input, Textarea } from './input';
import { RadioGroup, RadioGroupItem } from './radio-group';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './select';

const meta: Meta = { title: 'UI Kit / Form controls', tags: ['autodocs'] };
export default meta;

export const Fields: StoryObj = {
  render: () => (
    <div className="w-80 space-y-4 p-6">
      <Field label="Project name" optional>
        <Input placeholder="conduit-go" />
      </Field>
      <Field label="Default base branch" hint="New worktrees start from here.">
        <Input defaultValue="main" />
      </Field>
      <Field label="Project folder" error="This folder does not exist.">
        <Input defaultValue="/Users/dev/missing" />
      </Field>
      <Field label="Status">
        <Select defaultValue="todo">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="todo">To do</SelectItem>
            <SelectItem value="done">Done</SelectItem>
          </SelectContent>
        </Select>
      </Field>
      <Field label="Description">
        <Textarea rows={3} />
      </Field>
    </div>
  ),
};

const BOTS = ['Kyle', 'Backend', 'Frontend'];

function BotList() {
  const [selected, setSelected] = useState(['Kyle']);
  const all = selected.length === BOTS.length;
  return (
    <Field group label={`Bots (${selected.length}/${BOTS.length})`} className="w-64 p-6">
      <label className="flex cursor-pointer items-center gap-2 text-xs">
        <Checkbox
          checked={all || (selected.length > 0 && 'indeterminate')}
          onCheckedChange={() => setSelected(all ? [] : BOTS)}
        />
        All
      </label>
      {BOTS.map((bot) => (
        <label key={bot} className="flex cursor-pointer items-center gap-2 pl-4 text-xs">
          <Checkbox
            checked={selected.includes(bot)}
            onCheckedChange={(checked) =>
              setSelected((current) => (checked ? [...current, bot] : current.filter((name) => name !== bot)))
            }
          />
          {bot}
        </label>
      ))}
      <label className="flex items-center gap-2 pl-4 text-xs text-muted-foreground">
        <Checkbox disabled />
        Not available
      </label>
    </Field>
  );
}

export const Checkboxes: StoryObj = { render: () => <BotList /> };

export const RadioGroups: StoryObj = {
  render: () => (
    <div className="w-96 space-y-5 p-6">
      <Field label="Speed">
        <div>
          <RadioGroup variant="segmented" aria-label="Speed" defaultValue="standard">
            <RadioGroupItem value="standard">Standard</RadioGroupItem>
            <RadioGroupItem value="fast">Fast</RadioGroupItem>
            <RadioGroupItem value="max" disabled>
              Max
            </RadioGroupItem>
          </RadioGroup>
        </div>
      </Field>
      <Field label="Messages without @mention">
        <RadioGroup variant="boxes" defaultValue="all">
          <RadioGroupItem value="all">All active bots</RadioGroupItem>
          <RadioGroupItem value="default">Single default bot</RadioGroupItem>
        </RadioGroup>
      </Field>
      <Field label="Allow this command">
        <RadioGroup defaultValue="once">
          <RadioGroupItem value="once">Only this time</RadioGroupItem>
          <RadioGroupItem value="session">For the rest of this session</RadioGroupItem>
        </RadioGroup>
      </Field>
    </div>
  ),
};
