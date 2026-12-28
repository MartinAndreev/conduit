// Turns positions in the generated code into positions in the files of the plugin.

export interface SourceMapData {
  sources: string[];
  mappings: string;
}

export interface Position {
  file: string;
  line: number;
  column: number;
}

type Segment = [column: number, source: number, line: number, sourceColumn: number];

const digits = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

function decodeMappings(mappings: string): Segment[][] {
  const lines: Segment[][] = [];
  let [source, line, sourceColumn] = [0, 0, 0];
  for (const text of mappings.split(';')) {
    const segments: Segment[] = [];
    let column = 0;
    for (const part of text.split(',')) {
      const values: number[] = [];
      let [value, shift] = [0, 0];
      for (const char of part) {
        const digit = digits.indexOf(char);
        value += (digit & 31) << shift;
        shift += 5;
        if (digit & 32) continue;
        values.push(value & 1 ? -(value >> 1) : value >> 1);
        [value, shift] = [0, 0];
      }
      if (values.length === 0) continue;
      column += values[0];
      if (values.length < 4) continue;
      source += values[1];
      line += values[2];
      sourceColumn += values[3];
      segments.push([column, source, line, sourceColumn]);
    }
    lines.push(segments);
  }
  return lines;
}

export class SourceMap {
  private lines: Segment[][] | null = null;

  constructor(private readonly data: SourceMapData) {}

  /** line and column count from 1, as in a stack trace. */
  find(line: number, column: number): Position | null {
    this.lines ??= decodeMappings(this.data.mappings);
    const segment = this.lines[line - 1]?.filter(([start]) => start <= column - 1).at(-1);
    if (!segment) return null;
    return { file: this.data.sources[segment[1]], line: segment[2] + 1, column: segment[3] + 1 };
  }
}

export function formatPosition({ file, line, column }: Position): string {
  return `${file}:${line}:${column}`;
}

/**
 * Rewrites a stack trace to the files of the plugin and leaves out the lines
 * that are not from them. locate returns null for those.
 */
export function mapStack(stack: string, locate: (url: string, line: number, column: number) => Position | null): { stack: string; first: Position | null } {
  let first: Position | null = null;
  const out: string[] = [];
  for (const line of stack.split('\n')) {
    const match = /^\s*(?:at (?:async )?(?:(.*?) \()?|([^@]*)@)?([a-z][a-z0-9+.-]*:.*?):(\d+):(\d+)\)?$/i.exec(line);
    if (!match) continue;
    const position = locate(match[3], Number(match[4]), Number(match[5]));
    if (!position) continue;
    first ??= position;
    const name = match[1] || match[2];
    out.push(name ? `  at ${name} (${formatPosition(position)})` : `  at ${formatPosition(position)}`);
  }
  return { stack: out.join('\n'), first };
}
