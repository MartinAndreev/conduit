import { describe, expect, it } from 'vitest';
import { decideEdit, nextCell, type CellEditorType } from './data-table-editing';

const decide = (type: CellEditorType, draft: string | null | undefined, value: string | null) =>
  decideEdit({ type }, draft, value);
const changed = (value: string | null) => ({ kind: 'changed', value });
const unchanged = { kind: 'unchanged' };

describe('decideEdit', () => {
  it('saves only a real change, and tells NULL from an empty text', () => {
    expect(decide('text', undefined, 'a')).toEqual(unchanged);
    expect(decide('text', 'a', 'a')).toEqual(unchanged);
    expect(decide('text', '', null)).toEqual(changed(''));
    expect(decide('text', null, '')).toEqual(changed(null));
    expect(decide('text', null, null)).toEqual(unchanged);
  });

  it('keeps numbers as typed and refuses what is not one', () => {
    expect(decide('number', '9007199254740993', '1')).toEqual(changed('9007199254740993'));
    expect(decide('number', ' 0.10 ', '0.1')).toEqual(changed('0.10'));
    expect(decide('number', '-1.5e-7', '0')).toEqual(changed('-1.5e-7'));
    for (const text of ['1,5', '0x10', 'NaN', '12a', '.', '1e']) {
      expect(decide('number', text, '1')).toEqual({ kind: 'invalid', problem: 'number' });
    }
    expect(decide('number', '', '1')).toEqual({ kind: 'invalid', problem: 'empty' });
    expect(decide('number', '', null)).toEqual(unchanged);
  });

  it('keeps microseconds and the time zone', () => {
    const value = '2026-12-30 10:15:00.123456+02:00';
    expect(decide('datetime', value, value)).toEqual(unchanged);
    expect(decide('datetime', '2027-01-02 10:15:00.123456+02:00', value)).toEqual(changed('2027-01-02 10:15:00.123456+02:00'));
  });

  it('takes the same truth written in another way as no change', () => {
    expect(decide('boolean', 'true', 't')).toEqual(unchanged);
    expect(decide('boolean', 'false', '1')).toEqual(changed('false'));
    expect(decide('boolean', 'false', null)).toEqual(changed('false'));
  });

  it('refuses JSON that is wrong and keeps the line breaks of the value', () => {
    expect(decide('json', '{"a":', '{}')).toEqual({ kind: 'invalid', problem: 'json' });
    expect(decide('json', '{"a": 9007199254740993}', '{}')).toEqual(changed('{"a": 9007199254740993}'));
    expect(decide('multiline', 'a\nb', 'a\r\nb')).toEqual(unchanged);
    expect(decide('multiline', 'a\nc', 'a\r\nb')).toEqual(changed('a\r\nc'));
  });

  it('changes only the line breaks of the lines that changed', () => {
    expect(decide('multiline', 'a\nb\nc', 'a\r\nb\nc')).toEqual(unchanged);
    expect(decide('multiline', 'a\nb\nc!', 'a\r\nb\nc')).toEqual(changed('a\r\nb\nc!'));
    expect(decide('multiline', 'a\nnew\nb\nc', 'a\r\nb\nc')).toEqual(changed('a\r\nnew\r\nb\nc'));
    expect(decide('multiline', 'b\nc', 'a\r\nb\nc')).toEqual(changed('b\nc'));
    expect(decide('multiline', 'a\nb', 'a\rb')).toEqual(unchanged);
    expect(decide('multiline', 'a\nb', 'one line')).toEqual(changed('a\nb'));
  });
});

describe('nextCell', () => {
  it('goes row by row over the cells that take an edit, and ends', () => {
    const size = { rows: 3, columns: 3 };
    const editable = (row: number, column: number) => column > 0 && row !== 1;
    expect(nextCell({ row: 0, column: 2 }, 1, size, editable)).toEqual({ row: 2, column: 1 });
    expect(nextCell({ row: 2, column: 1 }, -1, size, editable)).toEqual({ row: 0, column: 2 });
    expect(nextCell({ row: 2, column: 2 }, 1, size, editable)).toBeUndefined();
    expect(nextCell({ row: 0, column: 1 }, -1, size, editable)).toBeUndefined();
  });
});
