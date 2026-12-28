import type { LanguageProblem } from '@/shared/lib/code-languages';

export interface LineEdit {
  /** First changed line, from 0. */
  from: number;
  removed: number;
  lines: string[];
}

export type ToWorker =
  | { type: 'open'; grammar: string; lines: string[] }
  | {
      type: 'update';
      version: number;
      /** In reverse order, so that one edit doesn't move the lines of the next. */
      edits: LineEdit[];
      /** Color the lines before this one. The rest waits until somebody scrolls to it. */
      to: number;
    };


export type FromWorker =
  | { type: 'ready' }
  | { type: 'problem'; problem: LanguageProblem }
  /** For each line: the number of tokens, then start, end and class (from 1) for each one. */
  | { type: 'tokens'; version: number; from: number; tokens: Uint32Array }
  | { type: 'idle'; version: number };
