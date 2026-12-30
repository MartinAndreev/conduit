import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { closeCompletion, completionStatus, currentCompletions, startCompletion } from '@codemirror/autocomplete';
import { undo } from '@codemirror/commands';
import { EditorView } from '@codemirror/view';
import { CodeEditor } from './code-editor';
import { Field } from './field';
import { KeyValue } from './key-value';
import { Split, SplitHandle } from './split';

afterEach(() => vi.unstubAllGlobals());

describe('KeyValue', () => {
  it('ties names to values and shows a dash for an empty one', () => {
    render(
      <KeyValue
        items={[
          { label: 'id', value: 42 },
          { label: 'note', value: '' },
          { label: 'zero', value: 0 },
        ]}
      />,
    );
    expect(screen.getAllByRole('term').map((term) => term.textContent)).toEqual(['id', 'note', 'zero']);
    expect(screen.getAllByRole('definition').map((value) => value.textContent)).toEqual(['42', '—', '0']);
  });

  it('copies a value and says so', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    render(<KeyValue items={[{ label: 'host', value: 'db.local', copyText: 'db.local' }]} />);
    fireEvent.click(screen.getByRole('button', { name: 'Copy host' }));
    expect(writeText).toHaveBeenCalledWith('db.local');
    expect(await screen.findByRole('button', { name: 'Copied host' })).toBeInTheDocument();
  });
});

describe('Split', () => {
  it('moves its border with the arrows and stays in its limits', () => {
    render(
      <Split aria-label="Resize list" defaultSize={200} min={150} max={260}>
        <div>List</div>
        <div>Detail</div>
      </Split>,
    );
    const handle = screen.getByRole('separator', { name: 'Resize list' });
    expect(handle).toHaveAttribute('aria-orientation', 'vertical');
    expect(handle).toHaveAttribute('aria-valuenow', '200');
    fireEvent.keyDown(handle, { key: 'ArrowRight' });
    expect(handle).toHaveAttribute('aria-valuenow', '216');
    expect(document.getElementById(handle.getAttribute('aria-controls')!)).toHaveStyle({ width: '216px' });
    fireEvent.keyDown(handle, { key: 'ArrowRight', shiftKey: true });
    expect(handle).toHaveAttribute('aria-valuenow', '260');
    fireEvent.keyDown(handle, { key: 'Home' });
    expect(handle).toHaveAttribute('aria-valuenow', '150');
    fireEvent.doubleClick(handle);
    expect(handle).toHaveAttribute('aria-valuenow', '200');
  });

  it('grows the pane below when the border goes up', () => {
    const onSizeChange = vi.fn();
    render(
      <SplitHandle
        aria-label="Resize"
        direction="column"
        pane="second"
        size={200}
        min={100}
        max={400}
        onSizeChange={onSizeChange}
      />,
    );
    const handle = screen.getByRole('separator');
    fireEvent.keyDown(handle, { key: 'ArrowUp' });
    expect(onSizeChange).toHaveBeenLastCalledWith(216);
    fireEvent.keyDown(handle, { key: 'ArrowRight' });
    expect(onSizeChange).toHaveBeenCalledTimes(1);
  });
});

describe('CodeEditor', () => {
  const editor = () => screen.getByRole('textbox');
  const type = (text: string) =>
    act(() => {
      const view = EditorView.findFromDOM(editor())!;
      view.dispatch({ changes: { from: view.state.doc.length, insert: text } });
    });

  it('reports typing, but not a value set from outside', () => {
    const onChange = vi.fn();
    const { rerender } = render(<CodeEditor aria-label="Query" language="sql" value="select" onChange={onChange} />);
    type(' 1');
    expect(onChange).toHaveBeenLastCalledWith('select 1');
    rerender(<CodeEditor aria-label="Query" language="sql" value="select 2" onChange={onChange} />);
    expect(editor()).toHaveTextContent('select 2');
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it('takes the name, the hint and the error of its field', () => {
    render(
      <Field label="Query" hint="Read only" error="Syntax error">
        <CodeEditor value="" />
      </Field>,
    );
    expect(editor()).toHaveAccessibleName('Query');
    expect(editor()).toHaveAccessibleDescription('Read only Syntax error');
    expect(editor()).toHaveAttribute('aria-invalid', 'true');
    fireEvent.click(screen.getByText('Query'));
    expect(editor()).toHaveFocus();
  });

  it('runs the newest onSubmit with Ctrl or Cmd + Enter', () => {
    const onSubmit = vi.fn();
    function Example() {
      const [value, setValue] = useState('select 1');
      return <CodeEditor aria-label="Query" value={value} onChange={setValue} onSubmit={(text) => onSubmit(text, value)} />;
    }
    render(<Example />);
    type(';');
    fireEvent.keyDown(editor(), { key: 'Enter', code: 'Enter', keyCode: 13, ctrlKey: true });
    expect(onSubmit).toHaveBeenCalledWith('select 1;', 'select 1;');
  });
});

describe('CodeEditor for queries', () => {
  const view = () => EditorView.findFromDOM(screen.getByRole('textbox'))!;
  const run = () => fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter', ctrlKey: true });
  const select = (anchor: number, head = anchor) => act(() => view().dispatch({ selection: { anchor, head } }));
  const suggested = async () => {
    act(() => void startCompletion(view()));
    await waitFor(() => expect(completionStatus(view().state)).toBe('active'));
    return currentCompletions(view().state).map((completion) => completion.label);
  };

  it('gives Cmd or Ctrl + Enter to onRun, with the selection', () => {
    const onRun = vi.fn();
    const onSubmit = vi.fn();
    render(<CodeEditor value="select 1; select 2" onRun={onRun} onSubmit={onSubmit} />);
    select(4);
    run();
    expect(onRun).toHaveBeenLastCalledWith({ text: 'select 1; select 2', from: 4, to: 4 });
    select(18, 10);
    run();
    expect(onRun).toHaveBeenLastCalledWith({ text: 'select 1; select 2', from: 10, to: 18 });
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('reports a moving selection at once and then only its last place', () => {
    vi.useFakeTimers();
    const onSelection = vi.fn();
    render(<CodeEditor value="select 1" onSelection={onSelection} />);
    select(1);
    select(2);
    select(3);
    expect(onSelection.mock.calls).toEqual([[{ from: 1, to: 1 }]]);
    act(() => void vi.advanceTimersByTime(500));
    expect(onSelection.mock.calls).toEqual([[{ from: 1, to: 1 }], [{ from: 3, to: 3 }]]);
    vi.useRealTimers();
  });

  it('suggests the given words and the columns after an alias, and keeps text and undo when they change', async () => {
    const schema = { users: ['id', 'email'], 'audit.log': ['at'] };
    const { rerender } = render(<CodeEditor value="" language="postgresql" schema={schema} />);
    act(() => view().dispatch({ changes: { from: 0, insert: 'select u. from users u' }, selection: { anchor: 9 } }));
    expect(await suggested()).toEqual(expect.arrayContaining(['id', 'email']));
    act(() => void closeCompletion(view()));

    rerender(<CodeEditor value="select u. from users u" language="postgresql" completions={[{ label: 'zeta_fn', kind: 'function' }]} />);
    expect(view().state.selection.main.head).toBe(9);
    act(() => view().dispatch({ changes: { from: 9, insert: 'zet' }, selection: { anchor: 12 } }));
    expect(await suggested()).toContain('zeta_fn');
    act(() => void undo(view()));
    act(() => void undo(view()));
    expect(view().state.doc.toString()).toBe('');
  });
});
