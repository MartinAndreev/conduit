// What editing a cell of a DataTable means, without React.

export type CellEditorType =
  | 'text'
  | 'multiline'
  | 'number'
  | 'boolean'
  | 'select'
  | 'date'
  | 'time'
  | 'datetime'
  | 'json';

export interface CellEditorSpec {
  type: CellEditorType;
  /** For `select`. */
  options?: Array<{ value: string; label: string }>;
  nullable?: boolean;
}

export interface CellValue {
  /** The raw text, null for NULL. */
  value: string | null;
  locked?: boolean;
  /** The value is not here yet: an open editor waits for it. */
  loading?: boolean;
}

export interface CellPosition {
  row: string;
  column: string;
}

export type CellProblem = 'number' | 'json' | 'empty' | 'locked';

export interface OpenCell extends CellPosition {
  editor: CellEditorSpec;
  /** Undefined until the user changes something, so that a newer value can still be shown. */
  draft?: string | null;
  /** The value that the draft began from. The cell can have another one by now. */
  base?: string | null;
  problem?: CellProblem;
  /** Where the row was, in case the next data does not have it. */
  index: number;
  /** A new one for each opening, so that an editor never takes over the state of another. */
  session: number;
}

export type CellEditingAction =
  | { type: 'open'; position: CellPosition; editor: CellEditorSpec; index: number }
  | { type: 'draft'; value: string | null; from: string | null }
  | { type: 'refuse'; problem: CellProblem }
  | { type: 'close' };

export interface CellEditingState {
  open?: OpenCell;
  sessions: number;
}

export function cellEditingReducer(state: CellEditingState, action: CellEditingAction): CellEditingState {
  switch (action.type) {
    case 'open': {
      const sessions = state.sessions + 1;
      return { sessions, open: { ...action.position, editor: action.editor, index: action.index, session: sessions } };
    }
    case 'draft':
      if (!state.open) return state;
      return {
        ...state,
        open: {
          ...state.open,
          draft: action.value,
          base: state.open.draft === undefined ? action.from : state.open.base,
          problem: undefined,
        },
      };
    case 'refuse':
      return state.open ? { ...state, open: { ...state.open, problem: action.problem } } : state;
    case 'close':
      return state.open ? { sessions: state.sessions } : state;
  }
}

// Kept as text: a JavaScript number would change big integers and drop the zeros of 0.10.
const NUMBER = /^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$/;

export function booleanOf(value: string | null): boolean | undefined {
  const text = value?.trim().toLowerCase();
  if (text === 'true' || text === 't' || text === '1' || text === 'yes') return true;
  if (text === 'false' || text === 'f' || text === '0' || text === 'no') return false;
  return undefined;
}

export type EditDecision =
  | { kind: 'unchanged' }
  | { kind: 'changed'; value: string | null }
  | { kind: 'invalid'; problem: CellProblem };

const LINE_BREAK = /\r\n|\r|\n/;

/**
 * Text fields turn every line break into "\n". This gives the lines that did not change the breaks that they had, and new
 * ones the first break of the value.
 */
function withLineBreaksOf(value: string | null, draft: string): string {
  const breaks = value?.match(/\r\n|\r|\n/g);
  if (!value || !breaks) return draft;
  const before = value.split(LINE_BREAK);
  const after = draft.split(LINE_BREAK);
  const shared = Math.min(before.length, after.length);
  let head = 0;
  while (head < shared && before[head] === after[head]) head += 1;
  let tail = 0;
  while (tail < shared - head && before[before.length - 1 - tail] === after[after.length - 1 - tail]) tail += 1;
  return after.reduce((text, line, index) => {
    if (index === 0) return line;
    const fromEnd = after.length - index;
    const kept = index <= head ? breaks[index - 1] : fromEnd <= tail ? breaks[breaks.length - fromEnd] : undefined;
    return text + (kept ?? breaks[0]) + line;
  }, '');
}

/** What saving the draft does to the value that it began from. */
export function decideEdit(editor: CellEditorSpec, draft: string | null | undefined, value: string | null): EditDecision {
  const unchanged: EditDecision = { kind: 'unchanged' };
  if (draft === undefined || draft === value) return unchanged;
  if (draft === null) return { kind: 'changed', value: null };
  let next = draft;
  switch (editor.type) {
    case 'boolean':
      // `t` and `1` are the same answer as `true`.
      if (booleanOf(draft) !== undefined && booleanOf(draft) === booleanOf(value)) return unchanged;
      break;
    case 'number':
    case 'date':
    case 'time':
    case 'datetime':
      next = draft.trim();
      if (next === '') return value === null ? unchanged : { kind: 'invalid', problem: 'empty' };
      if (next === value) return unchanged;
      if (editor.type === 'number' && !NUMBER.test(next)) return { kind: 'invalid', problem: 'number' };
      break;
    case 'json':
    case 'multiline':
    case 'text':
      next = withLineBreaksOf(value, draft);
      if (next === value) return unchanged;
      if (editor.type !== 'json') break;
      if (next.trim() === '' && value === null) return unchanged;
      try {
        JSON.parse(next);
      } catch {
        return { kind: 'invalid', problem: 'json' };
      }
  }
  return { kind: 'changed', value: next };
}

/** The next cell that takes an edit, row by row. Undefined at the end of the table. */
export function nextCell(
  from: { row: number; column: number },
  step: 1 | -1,
  size: { rows: number; columns: number },
  editable: (row: number, column: number) => boolean,
): { row: number; column: number } | undefined {
  for (let at = from.row * size.columns + from.column + step; at >= 0 && at < size.rows * size.columns; at += step) {
    const cell = { row: Math.floor(at / size.columns), column: at % size.columns };
    if (editable(cell.row, cell.column)) return cell;
  }
  return undefined;
}
