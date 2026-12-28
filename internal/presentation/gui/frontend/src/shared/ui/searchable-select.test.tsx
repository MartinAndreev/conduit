import { useState } from 'react';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Dialog, DialogContent, DialogTitle } from './dialog';
import { SearchableSelect } from './searchable-select';

beforeAll(() => {
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
});

const options = (count: number) =>
  Array.from({ length: count }, (_, i) => ({ value: `m${i + 1}`, label: `Model ${i + 1}` }));

function Example({ count, onChange = () => {} }: { count: number; onChange?: (value: string) => void }) {
  const [value, setValue] = useState('m2');
  return (
    <SearchableSelect
      ariaLabel="Model"
      value={value}
      onValueChange={(next) => {
        setValue(next);
        onChange(next);
      }}
      options={options(count)}
    />
  );
}

const press = (key: string) => fireEvent.keyDown(document.activeElement ?? document.body, { key });
const trigger = () => screen.getByRole('button', { name: 'Model' });

describe('SearchableSelect', () => {
  it('finds and picks an option with the keyboard and gives focus back', async () => {
    const onChange = vi.fn();
    render(<Example count={20} onChange={onChange} />);
    fireEvent.click(trigger());
    const search = screen.getByPlaceholderText('Search models...');
    expect(search).toHaveFocus();

    fireEvent.change(search, { target: { value: 'model 1' } }); // 1 and 10 to 19
    expect(screen.getAllByRole('option')).toHaveLength(11);
    press('ArrowDown');
    press('Enter');
    expect(onChange).toHaveBeenCalledWith('m10');
    expect(screen.queryByRole('listbox')).toBeNull();
    await waitFor(() => expect(trigger()).toHaveFocus());
  });

  it('starts on the chosen option and takes arrows in a short list without a search box', () => {
    const onChange = vi.fn();
    render(<Example count={3} onChange={onChange} />);
    fireEvent.click(trigger());
    expect(screen.queryByPlaceholderText('Search models...')).toBeNull();
    press('ArrowDown');
    press('Enter');
    expect(onChange).toHaveBeenCalledWith('m3');
  });

  it('closes only the list on Escape inside a dialog', () => {
    const onOpenChange = vi.fn();
    render(
      <Dialog open onOpenChange={onOpenChange}>
        <DialogContent aria-describedby={undefined}>
          <DialogTitle>New card</DialogTitle>
          <Example count={20} />
        </DialogContent>
      </Dialog>,
    );
    fireEvent.click(trigger());
    press('Escape');
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onOpenChange).not.toHaveBeenCalled();
    press('Escape');
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});
