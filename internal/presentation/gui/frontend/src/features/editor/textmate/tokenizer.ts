import { INITIAL, Registry, type IGrammar, type IRawGrammar, type StateStack } from '@shikijs/vscode-textmate';
import { createJavaScriptRegexEngine } from '@shikijs/engine-javascript';
import type { LineEdit } from './protocol';
import { TOKEN_CLASSES } from './scopes';

const MAX_LINE_LENGTH = 10_000;
const LINE_TIME_LIMIT_MS = 200;
const MAX_SLOW_LINES = 25;

export class InvalidGrammarError extends Error {}
export class SlowGrammarError extends Error {}

export function loadGrammar(text: string): IGrammar {
  let raw: IRawGrammar;
  try {
    raw = JSON.parse(text) as IRawGrammar;
  } catch {
    throw new InvalidGrammarError('The grammar is not valid JSON');
  }
  if (typeof raw?.scopeName !== 'string' || !Array.isArray(raw.patterns)) {
    throw new InvalidGrammarError('The grammar has no scopeName or patterns');
  }

  const engine = createJavaScriptRegexEngine({ forgiving: true });
  const registry = new Registry({
    onigLib: {
      createOnigScanner: (patterns) => engine.createScanner(patterns),
      createOnigString: (line) => engine.createString(line),
    },
    theme: {
      settings: [
        { settings: { foreground: classColor(0), background: classColor(0) } },
        ...TOKEN_CLASSES.map(({ scopes }, index) => ({ scope: scopes, settings: { foreground: classColor(index + 1) } })),
      ],
    },
    loadGrammar: (scope) => (scope === raw.scopeName ? raw : null),
  });
  const grammar = registry.loadGrammar(raw.scopeName);
  if (!grammar) throw new InvalidGrammarError('The grammar did not load');
  classByColor.set(grammar, registry.getColorMap().map((color) => (color ? parseInt(color.slice(1), 16) : 0)));
  return grammar;
}

// The theme gives each token class a color that is only its number.
const classColor = (index: number) => `#${index.toString(16).padStart(6, '0')}`;
const classByColor = new WeakMap<IGrammar, number[]>();

const foregroundOf = (metadata: number) => (metadata & 0b00000000111111111000000000000000) >>> 15;

interface Line {
  text: string;
  /** The grammar state the line was last read with, and the state after it. */
  begin: StateStack | null;
  end: StateStack | null;
}

export interface TokenizedLines {
  from: number;
  tokens: number[];
}

/**
 * Keeps the grammar state after each line, so that an edit reads again only the lines it changes: the edited ones, and
 * those after them until the state is the same as before.
 */
export class LineTokenizer {
  private lines: Line[];
  /** All lines before this one are up to date. */
  private next = 0;
  private slowLines = 0;
  private readonly classes: number[];

  constructor(
    private readonly grammar: IGrammar,
    lines: string[],
    private readonly now: () => number = () => performance.now(),
  ) {
    this.classes = classByColor.get(grammar) ?? [];
    this.lines = lines.map(newLine);
  }

  edit({ from, removed, lines }: LineEdit) {
    this.lines = this.lines.slice(0, from).concat(lines.map(newLine), this.lines.slice(from + removed));
    this.next = Math.min(this.next, from);
  }

  /** Reads one run of changed lines before `to`, for about `budgetMs`. Returns null when they are all up to date. */
  step(to: number, budgetMs: number): TokenizedLines | null {
    const end = Math.min(to, this.lines.length);
    while (this.next < end && this.isCurrent(this.next)) this.next++;
    if (this.next >= end) return null;

    const run: TokenizedLines = { from: this.next, tokens: [] };
    const deadline = this.now() + budgetMs;
    do {
      this.read(this.next, run.tokens);
      this.next++;
    } while (this.next < end && this.now() < deadline && !this.isCurrent(this.next));
    return run;
  }

  private stateBefore(index: number): StateStack {
    return index === 0 ? INITIAL : (this.lines[index - 1].end ?? INITIAL);
  }

  private isCurrent(index: number): boolean {
    return this.lines[index].begin?.equals(this.stateBefore(index)) ?? false;
  }

  private read(index: number, out: number[]) {
    const line = this.lines[index];
    const begin = this.stateBefore(index);
    const countAt = out.push(0) - 1;
    line.begin = begin;
    line.end = begin;
    if (line.text.length > MAX_LINE_LENGTH) return;

    let result = this.grammar.tokenizeLine2(line.text, begin, LINE_TIME_LIMIT_MS);
    // The first read of a rule also compiles it, which can take longer than the line itself.
    if (result.stoppedEarly) result = this.grammar.tokenizeLine2(line.text, begin, LINE_TIME_LIMIT_MS);
    if (result.stoppedEarly) {
      if (++this.slowLines >= MAX_SLOW_LINES) throw new SlowGrammarError();
      return;
    }
    line.end = result.ruleStack;

    const { tokens } = result;
    for (let i = 0; i < tokens.length; i += 2) {
      const tokenClass = this.classes[foregroundOf(tokens[i + 1])] ?? 0;
      const start = tokens[i];
      const end = Math.min(i + 2 < tokens.length ? tokens[i + 2] : line.text.length, line.text.length);
      if (!tokenClass || start >= end) continue;
      const last = out.length - 3;
      if (out[countAt] > 0 && out[last + 1] === start && out[last + 2] === tokenClass) {
        out[last + 1] = end;
      } else {
        out.push(start, end, tokenClass);
        out[countAt]++;
      }
    }
  }
}

function newLine(text: string): Line {
  return { text, begin: null, end: null };
}
