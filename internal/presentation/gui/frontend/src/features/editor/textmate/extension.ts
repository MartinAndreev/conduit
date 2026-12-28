import type { ChangeDesc, Extension, Range, Text } from '@codemirror/state';
import { Decoration, EditorView, ViewPlugin, type DecorationSet, type PluginValue, type ViewUpdate } from '@codemirror/view';
import { color } from '@codemirror/theme-one-dark';
import type { LanguageProblem } from '@/shared/lib/code-languages';
import type { FromWorker, LineEdit, ToWorker } from './protocol';
import { TOKEN_CLASSES, tokenClassName } from './scopes';

export const MAX_GRAMMAR_LENGTH = 2 * 1024 * 1024;
const LINES_AHEAD = 200;
const START_LIMIT_MS = 10_000;
const SILENCE_LIMIT_MS = 3_000;
const WATCH_EVERY_MS = 250;

const marks = TOKEN_CLASSES.map(({ name }) => Decoration.mark({ class: tokenClassName(name), inclusiveEnd: true }));

const styles: Record<string, Record<string, string>> = {
  comment: { color: color.stone, fontStyle: 'italic' },
  keyword: { color: color.violet },
  operator: { color: color.cyan },
  string: { color: color.sage },
  escape: { color: color.cyan },
  constant: { color: color.whiskey },
  function: { color: color.malibu },
  type: { color: color.chalky },
  property: { color: color.coral },
  heading: { color: color.coral, fontWeight: 'bold' },
  strong: { fontWeight: 'bold' },
  emphasis: { fontStyle: 'italic' },
  invalid: { color: color.invalid },
  text: { color: color.ivory },
};
const theme = EditorView.theme(
  Object.fromEntries(Object.entries(styles).map(([name, style]) => [`.${tokenClassName(name)}`, style])),
);

export interface TextMateOptions {
  /** The text of a `.tmLanguage.json` file. */
  grammar: string;
  /** Called at most once. The editor is already plain text by then. */
  onProblem?: (problem: LanguageProblem) => void;
  createWorker?: () => Worker;
}

function startWorker(): Worker {
  return new Worker(new URL('./worker.ts', import.meta.url), { type: 'module' });
}

/**
 * Colors a file with a TextMate grammar. The grammar comes from a stranger, and a regular expression can't be stopped
 * once it runs, so it runs in a worker that is thrown away when it stays silent for too long.
 */
export function textMate(options: TextMateOptions): Extension {
  return [ViewPlugin.define((view) => new TextMateColors(view, options), { decorations: (v) => v.decorations }), theme];
}

interface SentChange {
  version: number;
  before: Text;
  changes: ChangeDesc;
}

type Tokens = Extract<FromWorker, { type: 'tokens' }>;

class TextMateColors implements PluginValue {
  decorations: DecorationSet = Decoration.none;
  private worker: Worker | null = null;
  private watch: ReturnType<typeof setInterval> | undefined;
  private frame = 0;
  private ready = false;
  private destroyed = false;
  private silentMs = 0;
  private version = 0;
  private doneVersion = 0;
  private to = 0;
  /** Changes the worker may not have seen yet when it sent its last message. */
  private sent: SentChange[] = [];
  private arrived: Tokens[] = [];

  constructor(
    private readonly view: EditorView,
    private readonly options: TextMateOptions,
  ) {
    if (options.grammar.length > MAX_GRAMMAR_LENGTH) {
      this.fail('too_large');
      return;
    }
    try {
      this.worker = (options.createWorker ?? startWorker)();
    } catch {
      this.fail('failed');
      return;
    }
    this.worker.onmessage = (event: MessageEvent<FromWorker>) => this.receive(event.data);
    this.worker.onerror = () => this.fail('failed');
    this.watch = setInterval(() => this.checkSilence(), WATCH_EVERY_MS);
    this.post({ type: 'open', grammar: options.grammar, lines: view.state.doc.toJSON() });
    this.request([]);
  }

  update(update: ViewUpdate) {
    if (!this.worker) return;
    if (update.docChanged) {
      this.decorations = this.decorations.map(update.changes);
      this.sent.push({ version: this.version + 1, before: update.startState.doc, changes: update.changes.desc });
      this.request(lineEdits(update));
    } else if (update.viewportChanged && this.lastLine() !== this.to) {
      this.request([]);
    }
  }

  destroy() {
    this.destroyed = true;
    this.stop();
  }

  private stop() {
    clearInterval(this.watch);
    cancelAnimationFrame(this.frame);
    if (this.worker) {
      this.worker.onmessage = null;
      this.worker.terminate();
    }
    this.worker = null;
    this.sent = [];
    this.arrived = [];
  }

  private lastLine(): number {
    const { doc } = this.view.state;
    return Math.min(doc.lines, doc.lineAt(this.view.viewport.to).number + LINES_AHEAD);
  }

  private request(edits: LineEdit[]) {
    this.to = this.lastLine();
    this.post({ type: 'update', version: ++this.version, edits, to: this.to });
  }

  private post(message: ToWorker) {
    this.worker?.postMessage(message);
  }

  private receive(message: FromWorker) {
    this.silentMs = 0;
    switch (message.type) {
      case 'ready':
        this.ready = true;
        return;
      case 'problem':
        this.fail(message.problem);
        return;
      case 'idle':
        this.doneVersion = message.version;
        if (!this.arrived.length) this.forgetSent(message.version);
        return;
      case 'tokens':
        this.arrived.push(message);
        this.frame ||= requestAnimationFrame(() => this.show());
    }
  }

  // Counts turns of the timer and not the clock: a computer that wakes up is not a slow grammar.
  private checkSilence() {
    if (this.ready && this.doneVersion === this.version) return;
    this.silentMs += WATCH_EVERY_MS;
    if (this.silentMs >= (this.ready ? SILENCE_LIMIT_MS : START_LIMIT_MS)) this.fail('too_slow');
  }

  private forgetSent(version: number) {
    while (this.sent.length && this.sent[0].version <= version) this.sent.shift();
  }

  private show() {
    this.frame = 0;
    for (const tokens of this.arrived.splice(0)) this.apply(tokens);
    this.view.dispatch({});
  }

  /** The tokens are for the text at `version`; they move with everything typed since then. */
  private apply({ version, from, tokens }: Tokens) {
    this.forgetSent(version);
    const doc = this.sent[0]?.before ?? this.view.state.doc;
    const mapPos = (pos: number, side: number) => this.sent.reduce((at, { changes }) => changes.mapPos(at, side), pos);

    const add: Range<Decoration>[] = [];
    let line = from;
    for (let i = 0; i < tokens.length; line++) {
      const { from: lineStart } = doc.line(line + 1);
      const end = i + 1 + tokens[i] * 3;
      for (i++; i < end; i += 3) {
        const start = mapPos(lineStart + tokens[i], 1);
        const stop = mapPos(lineStart + tokens[i + 1], -1);
        if (start < stop) add.push(marks[tokens[i + 2] - 1].range(start, stop));
      }
    }
    const filterFrom = mapPos(doc.line(from + 1).from, -1);
    const filterTo = mapPos(doc.line(line).to, 1);
    this.decorations = this.decorations.update({
      add,
      filterFrom,
      filterTo,
      filter: (start, stop) => stop <= filterFrom || start >= filterTo,
    });
  }

  private fail(problem: LanguageProblem) {
    this.stop();
    this.decorations = Decoration.none;
    // Can be called from the constructor, when the view can't be changed yet.
    setTimeout(() => {
      if (this.destroyed) return;
      this.view.dispatch({});
      this.options.onProblem?.(problem);
    });
  }
}

/** The changed lines, last one first. Changes that touch the same line become one edit. */
export function lineEdits({ startState, state, changes }: Pick<ViewUpdate, 'startState' | 'state' | 'changes'>): LineEdit[] {
  const ranges: Array<{ fromA: number; toA: number; fromB: number; toB: number }> = [];
  changes.iterChanges((fromA, toA, fromB, toB) => {
    const range = {
      fromA: startState.doc.lineAt(fromA).number,
      toA: startState.doc.lineAt(toA).number,
      fromB: state.doc.lineAt(fromB).number,
      toB: state.doc.lineAt(toB).number,
    };
    const last = ranges[ranges.length - 1];
    if (last && range.fromA <= last.toA) {
      last.toA = range.toA;
      last.toB = range.toB;
    } else {
      ranges.push(range);
    }
  });
  return ranges.reverse().map(({ fromA, toA, fromB, toB }) => ({
    from: fromA - 1,
    removed: toA - fromA + 1,
    lines: Array.from({ length: toB - fromB + 1 }, (_, i) => state.doc.line(fromB + i).text),
  }));
}
