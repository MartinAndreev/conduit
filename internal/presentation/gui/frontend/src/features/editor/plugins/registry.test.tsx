import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import { EditorView } from '@codemirror/view';
import { toggleComment, undo } from '@codemirror/commands';
import { matchBrackets } from '@codemirror/language';
import { CodeMirrorEditor } from '../components/CodeMirrorEditor';
import miniGrammar from '../textmate/fixtures/mini.tmLanguage.json';
import { resolveEditorLanguage, setPluginLanguages, type PluginLanguage } from './registry';

const plugin = (over: Partial<PluginLanguage> = {}): PluginLanguage => ({
  key: 'acme/mini@1',
  name: 'Mini',
  extensions: ['.mini'],
  filenames: ['Minifile'],
  comments: { line: '#' },
  brackets: [['<', '>'], ['do', 'end']],
  loadGrammar: async () => JSON.stringify(miniGrammar),
  ...over,
});

afterEach(() => act(() => setPluginLanguages([])));

describe('resolveEditorLanguage', () => {
  it('finds a plugin language by extension or by the exact file name', () => {
    setPluginLanguages([plugin()]);
    expect(resolveEditorLanguage('text', 'src/A.MINI')?.name).toBe('Mini');
    expect(resolveEditorLanguage('text', 'src/Minifile')?.name).toBe('Mini');
    expect(resolveEditorLanguage('text', 'src/minifile')).toBeNull();
  });

  it('takes the longest extension, and puts plugins before the languages of Conduit', () => {
    setPluginLanguages([
      plugin({ key: 'php', name: 'My PHP', extensions: ['.php'] }),
      plugin({ key: 'blade', name: 'Blade', extensions: ['.blade.php'] }),
    ]);
    expect(resolveEditorLanguage('php', 'a.blade.php')?.name).toBe('Blade');
    expect(resolveEditorLanguage('php', 'a.php')?.name).toBe('My PHP');
    setPluginLanguages([]);
    expect(resolveEditorLanguage('php', 'a.php')?.name).toBe('php');
  });
});

describe('an open editor', () => {
  function openEditor() {
    const onChange = vi.fn();
    render(
      <CodeMirrorEditor
        filePath="a.mini"
        language="text"
        value="let <a>"
        wordWrap
        diagnostics={[]}
        onChange={onChange}
        onSave={() => {}}
      />,
    );
    return EditorView.findFromDOM(screen.getByLabelText('CodeMirror editor'))!;
  }

  it('follows a plugin that comes and goes, and keeps the text, the cursor and undo', async () => {
    const view = openEditor();
    act(() => view.dispatch({ changes: { from: 7, insert: '!' }, selection: { anchor: 3 } }));

    act(() => setPluginLanguages([plugin()]));
    await waitFor(() => expect(matchBrackets(view.state, 4, 1, { brackets: '<>' })?.matched).toBe(true));
    await waitFor(() => {
      act(() => void toggleComment(view));
      expect(view.state.doc.toString()).toBe('# let <a>!');
    });
    expect(view.state.selection.main.head).toBe(5);

    act(() => setPluginLanguages([]));
    expect(toggleComment(view)).toBe(false);
    act(() => void undo(view));
    act(() => void undo(view));
    expect(view.state.doc.toString()).toBe('let <a>');
  });

  it('says why a file has no colors', async () => {
    openEditor();
    act(() => setPluginLanguages([plugin({ loadGrammar: async () => Promise.reject(new Error('gone')) })]));
    expect(await screen.findByText(/the language could not be loaded/)).toBeInTheDocument();
    act(() => setPluginLanguages([]));
    expect(screen.queryByText(/the language could not be loaded/)).toBeNull();
  });
});
