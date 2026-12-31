import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { EditorView } from '@codemirror/view';
import { CodeMirrorEditor } from './CodeMirrorEditor';

const props = { filePath: 'a.txt', language: 'text', wordWrap: false, diagnostics: [], onSave: () => {} };

function editorIn(container: HTMLElement) {
  return EditorView.findFromDOM(container.querySelector<HTMLElement>('.cm-editor')!)!;
}

describe('CodeMirrorEditor line ends', () => {
  it('does not change a file with Windows line ends when it opens, and keeps them after an edit', () => {
    const onChange = vi.fn();
    const { container, rerender } = render(<CodeMirrorEditor {...props} value={'one\r\ntwo\r\n'} onChange={onChange} />);
    expect(onChange).not.toHaveBeenCalled();

    editorIn(container).dispatch({ changes: { from: 3, insert: '!' } });
    expect(onChange).toHaveBeenLastCalledWith('one!\r\ntwo\r\n');

    rerender(<CodeMirrorEditor {...props} value={'one!\r\ntwo\r\n'} onChange={onChange} />);
    expect(onChange).toHaveBeenCalledTimes(1);

    rerender(<CodeMirrorEditor {...props} value={'one!\ntwo\n'} onChange={onChange} />);
    editorIn(container).dispatch({ changes: { from: 0, insert: '\n' } });
    expect(onChange).toHaveBeenLastCalledWith('\none!\ntwo\n');
  });
});

describe('renaming a symbol', () => {
  const open = (onRename: (line: number, character: number, name: string) => Promise<boolean>) => {
    const { container } = render(
      <CodeMirrorEditor {...props} value={'var a\n  total(1)\n'} onChange={() => {}} onRename={onRename} />,
    );
    const view = editorIn(container);
    view.dispatch({ selection: { anchor: 10 } });
    fireEvent.keyDown(view.contentDOM, { key: 'F2', code: 'F2', keyCode: 113 });
    return { view, field: screen.getByLabelText<HTMLInputElement>('New name of total') };
  };

  it('takes the new name in place of the old one and stays open when nothing was renamed', async () => {
    const onRename = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    const { view, field } = open(onRename);
    expect(field.value).toBe('total');

    fireEvent.change(field, { target: { value: 'sum' } });
    fireEvent.keyDown(field, { key: 'Enter' });
    expect(onRename).toHaveBeenLastCalledWith(1, 2, 'sum');
    await waitFor(() => expect(field.readOnly).toBe(false));
    expect(field.isConnected).toBe(true);

    fireEvent.keyDown(field, { key: 'Enter' });
    await waitFor(() => expect(field.isConnected).toBe(false));
    expect(view.state.doc.toString()).toBe('var a\n  total(1)\n');
  });

  it('closes without a rename on Escape and when the name is the same', () => {
    const onRename = vi.fn();
    for (const key of ['Escape', 'Enter']) {
      const { field } = open(onRename);
      fireEvent.keyDown(field, { key });
      expect(field.isConnected).toBe(false);
    }
    expect(onRename).not.toHaveBeenCalled();
  });
});
