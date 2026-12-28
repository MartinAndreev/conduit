import { describe, expect, it } from 'vitest';
import { EditorState } from '@codemirror/state';
import { EditorView } from '@codemirror/view';
import { ensureSyntaxTree } from '@codemirror/language';
import { codeLanguages, findCodeLanguage, LanguageSlot } from './code-languages';

describe('findCodeLanguage', () => {
  it('has the first languages ready at once', () => {
    for (const name of Object.keys(codeLanguages)) expect(findCodeLanguage(name)?.ready).toBeTruthy();
    expect(findCodeLanguage('text', 'src/main.go')?.key).toBe('go');
    expect(findCodeLanguage(undefined, 'docs/a.MDX')?.key).toBe('markdown');
  });

  it.each([
    ['Main.java', 'Java'],
    ['a/b/App.KT', 'Kotlin'],
    ['Dockerfile', 'Dockerfile'],
    ['Dockerfile.dev', 'Dockerfile'],
    ['CMakeLists.txt', 'CMake'],
    ['Makefile', 'Shell'],
    ['Gemfile', 'Ruby'],
    ['.env.local', 'Properties files'],
    ['View.m', 'Objective-C'],
    ['config.toml', 'TOML'],
  ])('finds %s in the bundled pack', (path, name) => {
    expect(findCodeLanguage('text', path)?.name).toBe(name);
  });

  it('finds a bundled language by name', () => {
    expect(findCodeLanguage('bash', 'bin/run')?.name).toBe('Shell');
  });

  it('leaves unknown files plain', () => {
    expect(findCodeLanguage('text', 'notes.txt')).toBeNull();
    expect(findCodeLanguage('constructor', 'LICENSE')).toBeNull();
    expect(findCodeLanguage()).toBeNull();
  });
});

describe('LanguageSlot', () => {
  it('shows the last language that was asked for, also when an earlier one loads later', async () => {
    const slot = new LanguageSlot();
    const view = new EditorView({ state: EditorState.create({ doc: 'a = 1', extensions: slot.start(null) }) });
    const toml = findCodeLanguage('toml')!;
    slot.show(view, { ...toml, load: () => new Promise((done) => setTimeout(() => void toml.load(() => {}).then(done), 20)) });
    slot.show(view, findCodeLanguage('python'));
    await new Promise((done) => setTimeout(done, 60));
    expect(ensureSyntaxTree(view.state, 5)?.topNode.name).toBe('Script');

    slot.show(view, toml);
    await expect.poll(() => ensureSyntaxTree(view.state, 5)?.topNode.name).not.toBe('Script');
    view.destroy();
  });
});
