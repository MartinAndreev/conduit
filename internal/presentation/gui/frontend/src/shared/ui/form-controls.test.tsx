import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Checkbox } from './checkbox';
import { Field } from './field';
import { Input, Textarea } from './input';
import { RadioGroup, RadioGroupItem } from './radio-group';
import { SearchableSelect } from './searchable-select';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './select';
import { HintTooltip, TooltipProvider } from './tooltip';

describe('Field', () => {
  it('names every kind of control by its label', () => {
    render(
      <>
        <Field label="Title">
          <Input />
        </Field>
        <Field label="Notes">
          <Textarea />
        </Field>
        <Field label="Status">
          <Select value="todo">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="todo">To do</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <Field label="Model">
          <SearchableSelect value="a" onValueChange={() => {}} options={[{ value: 'a', label: 'Model A' }]} />
        </Field>
        <Field label="Speed">
          <RadioGroup value="fast">
            <RadioGroupItem value="fast">Fast</RadioGroupItem>
          </RadioGroup>
        </Field>
      </>,
    );
    expect(screen.getByRole('textbox', { name: 'Title' })).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Notes' })).toBeInTheDocument();
    expect(screen.getByLabelText('Status')).toHaveTextContent('To do');
    expect(screen.getByLabelText('Model')).toHaveTextContent('Model A');
    expect(screen.getByRole('radiogroup', { name: 'Speed' })).toBeInTheDocument();
  });

  it('reads the hint and the error with the control', () => {
    const { rerender } = render(
      <Field label="Branch" hint="Used for new worktrees">
        <Input />
      </Field>,
    );
    expect(screen.getByLabelText('Branch')).toHaveAccessibleDescription('Used for new worktrees');
    expect(screen.getByLabelText('Branch')).not.toHaveAttribute('aria-invalid');

    rerender(
      <Field label="Branch" hint="Used for new worktrees" error="No such branch">
        <Input />
      </Field>,
    );
    expect(screen.getByLabelText('Branch')).toHaveAccessibleDescription('Used for new worktrees No such branch');
    expect(screen.getByLabelText('Branch')).toBeInvalid();
    expect(screen.getByRole('alert')).toHaveTextContent('No such branch');
  });

  it('names a group without taking over the labels inside it', () => {
    render(
      <Field group label="Bots" hint="At least one">
        <label>
          <Checkbox /> Kyle
        </label>
        <Input aria-label="Filter" />
      </Field>,
    );
    expect(screen.getByRole('group', { name: 'Bots' })).toHaveAccessibleDescription('At least one');
    expect(screen.getByRole('checkbox', { name: 'Kyle' })).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Filter' })).not.toHaveAttribute('id');
  });
});

describe('Checkbox', () => {
  it('changes once when its label is clicked', () => {
    const onCheckedChange = vi.fn();
    render(
      <label>
        <Checkbox checked={false} onCheckedChange={onCheckedChange} />
        <span>Kyle</span>
      </label>,
    );
    fireEvent.click(screen.getByText('Kyle'));
    expect(onCheckedChange).toHaveBeenCalledTimes(1);
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });

  it('shows a partly selected list as mixed', () => {
    render(<Checkbox aria-label="All" checked="indeterminate" />);
    expect(screen.getByRole('checkbox', { name: 'All' })).toBePartiallyChecked();
  });

  it('does not send the form it is in', () => {
    const onSubmit = vi.fn((event: React.FormEvent) => event.preventDefault());
    render(
      <form onSubmit={onSubmit}>
        <Checkbox aria-label="Kyle" />
      </form>,
    );
    fireEvent.click(screen.getByRole('checkbox'));
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByRole('checkbox')).toBeChecked();
  });
});

describe('RadioGroup', () => {
  function Speed({ onChange = () => {} }: { onChange?: (value: string) => void }) {
    const [value, setValue] = useState('');
    return (
      <TooltipProvider>
        <RadioGroup
          variant="segmented"
          aria-label="Speed"
          value={value}
          onValueChange={(next) => {
            setValue(next);
            onChange(next);
          }}
        >
          <RadioGroupItem value="">Standard</RadioGroupItem>
          <HintTooltip label="Costs more">
            <RadioGroupItem value="fast">Fast</RadioGroupItem>
          </HintTooltip>
          <RadioGroupItem value="max" disabled>
            Max
          </RadioGroupItem>
        </RadioGroup>
      </TooltipProvider>
    );
  }

  it('chooses one item, also when a tooltip is around it', () => {
    const onChange = vi.fn();
    render(<Speed onChange={onChange} />);
    expect(screen.getByRole('radio', { name: 'Standard' })).toBeChecked();

    fireEvent.click(screen.getByRole('radio', { name: 'Fast' }));
    expect(onChange).toHaveBeenCalledWith('fast');
    expect(screen.getByRole('radio', { name: 'Fast' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Standard' })).not.toBeChecked();
  });

  it('ignores a disabled item', () => {
    const onChange = vi.fn();
    render(<Speed onChange={onChange} />);
    fireEvent.click(screen.getByRole('radio', { name: 'Max' }));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('chooses by the text next to the dot in a list', () => {
    const onChange = vi.fn();
    render(
      <RadioGroup aria-label="Scope" onValueChange={onChange}>
        <RadioGroupItem value="once">Only this time</RadioGroupItem>
      </RadioGroup>,
    );
    fireEvent.click(screen.getByText('Only this time'));
    expect(onChange).toHaveBeenCalledWith('once');
  });
});
