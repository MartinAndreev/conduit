import { describe, expect, it, vi } from 'vitest';
import miniGrammar from './fixtures/mini.tmLanguage.json';
import { TOKEN_CLASSES } from './scopes';
import { InvalidGrammarError, LineTokenizer, loadGrammar, SlowGrammarError, type TokenizedLines } from './tokenizer';

const mini = JSON.stringify(miniGrammar);

/** Runs until all lines are read, and returns the colored pieces of each line that was read. */
function readAll(tokenizer: LineTokenizer, lines: string[], to = lines.length) {
  const read: Record<number, string[]> = {};
  for (let run: TokenizedLines | null; (run = tokenizer.step(to, 1000)); ) {
    let line = run.from;
    for (let i = 0; i < run.tokens.length; line++) {
      const end = i + 1 + run.tokens[i] * 3;
      read[line] = [];
      for (i++; i < end; i += 3) {
        const [from, until, tokenClass] = run.tokens.slice(i, i + 3);
        read[line].push(`${TOKEN_CLASSES[tokenClass - 1].name}:${lines[line].slice(from, until)}`);
      }
    }
  }
  return read;
}

describe('LineTokenizer', () => {
  it('gives each token the class of its scope', () => {
    const lines = ['let x 12 # note', '"a\\n"'];
    expect(readAll(new LineTokenizer(loadGrammar(mini), lines), lines)).toEqual({
      0: ['keyword:let', 'constant:12', 'comment:# note'],
      1: ['string:"a', 'escape:\\n', 'string:"'],
    });
  });

  it('reads only what is asked for', () => {
    const lines = Array.from({ length: 100 }, () => 'let');
    const tokenizer = new LineTokenizer(loadGrammar(mini), lines);
    expect(Object.keys(readAll(tokenizer, lines, 10))).toHaveLength(10);
    expect(Object.keys(readAll(tokenizer, lines, 30))).toHaveLength(20);
  });

  it('reads one line again after a small edit, and the lines below only when their state changes', () => {
    const lines = ['let a', 'let b', 'let c', '/* x */', 'let d'];
    const tokenizer = new LineTokenizer(loadGrammar(mini), lines);
    readAll(tokenizer, lines);

    lines[1] = 'let bb';
    tokenizer.edit({ from: 1, removed: 1, lines: [lines[1]] });
    expect(Object.keys(readAll(tokenizer, lines))).toEqual(['1']);

    lines[1] = '/* bb';
    tokenizer.edit({ from: 1, removed: 1, lines: [lines[1]] });
    expect(readAll(tokenizer, lines)).toEqual({ 1: ['comment:/* bb'], 2: ['comment:let c'], 3: ['comment:/* x */'] });

    lines.splice(1, 1);
    tokenizer.edit({ from: 1, removed: 1, lines: [] });
    expect(readAll(tokenizer, lines)).toEqual({ 1: ['keyword:let'], 2: ['comment:/* x */'] });
  });

  it('leaves a very long line plain and goes on', () => {
    const lines = ['let '.repeat(5000), 'let'];
    expect(readAll(new LineTokenizer(loadGrammar(mini), lines), lines)).toEqual({ 0: [], 1: ['keyword:let'] });
  });

  it('gives up on a grammar that is slow line after line', () => {
    const grammar = loadGrammar(mini);
    const lines = Array.from({ length: 100 }, () => 'let');
    const tokenizer = new LineTokenizer(grammar, lines);
    vi.spyOn(grammar, 'tokenizeLine2').mockImplementation((_, state) => ({
      tokens: new Uint32Array(),
      ruleStack: state!,
      stoppedEarly: true,
    }));
    expect(() => readAll(tokenizer, lines)).toThrow(SlowGrammarError);
  });

  it('refuses a file that is not a grammar', () => {
    expect(() => loadGrammar('{')).toThrow(InvalidGrammarError);
    expect(() => loadGrammar('null')).toThrow(InvalidGrammarError);
    expect(() => loadGrammar('{"name":"x"}')).toThrow(InvalidGrammarError);
  });

  it('skips a pattern that is not a valid regular expression', () => {
    const grammar = JSON.stringify({
      scopeName: 'source.x',
      patterns: [{ match: '(', name: 'string' }, { match: 'let', name: 'keyword' }],
    });
    expect(readAll(new LineTokenizer(loadGrammar(grammar), ['let']), ['let'])).toEqual({ 0: ['keyword:let'] });
  });
});
