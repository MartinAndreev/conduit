import { afterEach, describe, expect, it, vi } from 'vitest';
import { EditorState, type TransactionSpec } from '@codemirror/state';
import { EditorView } from '@codemirror/view';
import { lineEdits, MAX_GRAMMAR_LENGTH, textMate } from './extension';
import type { FromWorker, ToWorker } from './protocol';

class FakeWorker {
  onmessage: ((event: { data: FromWorker }) => void) | null = null;
  sent: ToWorker[] = [];
  terminate = vi.fn();
  postMessage(message: ToWorker) {
    this.sent.push(message);
  }
  reply(message: FromWorker) {
    this.onmessage?.({ data: message });
  }
}

function open(doc: string, grammar = '{}') {
  const worker = new FakeWorker();
  const onProblem = vi.fn();
  const view = new EditorView({
    parent: document.body,
    state: EditorState.create({
      doc,
      extensions: textMate({ grammar, onProblem, createWorker: () => worker as unknown as Worker }),
    }),
  });
  views.push(view);
  const colored = () => [...view.contentDOM.querySelectorAll('[class^=cm-tm-]')].map((node) => node.textContent);
  return { worker, onProblem, view, colored };
}

const views: EditorView[] = [];
afterEach(() => {
  views.splice(0).forEach((view) => view.destroy());
  vi.useRealTimers();
});

const letAtStart = Uint32Array.of(1, 0, 3, 2);

describe('textMate', () => {
  it('moves colors that come late to where the text is now', async () => {
    const { worker, view, colored } = open('let a');
    worker.reply({ type: 'ready' });
    view.dispatch({ changes: { from: 0, insert: '  ' } });
    worker.reply({ type: 'tokens', version: 1, from: 0, tokens: letAtStart });
    await vi.waitFor(() => expect(colored()).toEqual(['let']));
    expect(view.state.doc.toString()).toBe('  let a');
  });

  it('replaces the colors of the lines that were read again, and only them', async () => {
    const { worker, view, colored } = open('let a\nlet b');
    worker.reply({ type: 'tokens', version: 1, from: 0, tokens: Uint32Array.of(1, 0, 3, 2, 1, 0, 3, 2) });
    await vi.waitFor(() => expect(colored()).toEqual(['let', 'let']));

    view.dispatch({ changes: { from: 0, to: 3, insert: 'x' } });
    worker.reply({ type: 'tokens', version: 2, from: 0, tokens: Uint32Array.of(0) });
    await vi.waitFor(() => expect(colored()).toEqual(['let']));
  });

  it('stops a worker that hangs, and shows plain text', () => {
    vi.useFakeTimers();
    const { worker, onProblem, colored } = open('let a');
    worker.reply({ type: 'ready' });
    vi.advanceTimersByTime(4000);
    expect(worker.terminate).toHaveBeenCalled();
    expect(onProblem).toHaveBeenCalledExactlyOnceWith('too_slow');
    expect(colored()).toEqual([]);
  });

  it('leaves an idle worker alone', () => {
    vi.useFakeTimers();
    const { worker, onProblem } = open('let a');
    worker.reply({ type: 'ready' });
    worker.reply({ type: 'idle', version: 1 });
    vi.advanceTimersByTime(60_000);
    expect(worker.terminate).not.toHaveBeenCalled();
    expect(onProblem).not.toHaveBeenCalled();
  });

  it('refuses a grammar that is too large without starting a worker', async () => {
    const { worker, onProblem } = open('let a', ' '.repeat(MAX_GRAMMAR_LENGTH + 1));
    await vi.waitFor(() => expect(onProblem).toHaveBeenCalledWith('too_large'));
    expect(worker.sent).toEqual([]);
  });

  it('stops the worker with the editor', () => {
    const { worker, view } = open('let a');
    view.destroy();
    expect(worker.terminate).toHaveBeenCalled();
  });
});

describe('lineEdits', () => {
  const doc = 'one\ntwo\nthree\nfour';
  const cases: Record<string, TransactionSpec['changes']> = {
    typing: { from: 5, insert: 'x' },
    'a new line': { from: 5, insert: '\n' },
    'joined lines': { from: 3, to: 4 },
    'two places on one line': [{ from: 0, insert: 'a' }, { from: 2, insert: 'b\nc' }],
    'far places': [{ from: 1, insert: '\n\n' }, { from: 8, to: 14 }, { from: 18, insert: '!' }],
    'the end of one line and the start of the next': [{ from: 3, insert: 'a' }, { from: 4, insert: 'b' }],
    'all of it': { from: 0, to: doc.length, insert: 'new\ntext' },
    nothing: { from: 0, to: doc.length },
  };
  it.each(Object.entries(cases))('describes %s', (_, changes) => {
    const transaction = EditorState.create({ doc }).update({ changes });
    const lines = doc.split('\n');
    for (const edit of lineEdits(transaction)) lines.splice(edit.from, edit.removed, ...edit.lines);
    expect(lines).toEqual(transaction.state.doc.toJSON());
  });
});
