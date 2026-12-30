// What a CodeEditor suggests besides what its language knows by itself.

import type { CompletionContext, CompletionResult, Completion } from '@codemirror/autocomplete';
import { MySQL, PostgreSQL, schemaCompletionSource, SQLite, StandardSQL, type SQLDialect } from '@codemirror/lang-sql';
import { EditorState, type Extension } from '@codemirror/state';

export interface CodeCompletion {
  label: string;
  kind?: 'table' | 'column' | 'keyword' | 'function' | 'value';
  detail?: string;
}

const KINDS = { table: 'class', column: 'property', keyword: 'keyword', function: 'function', value: 'constant' };

const SQL_DIALECTS: Record<string, SQLDialect> = {
  sql: StandardSQL,
  postgresql: PostgreSQL,
  mysql: MySQL,
  sqlite: SQLite,
};

const WORD = /[\p{L}\p{N}_$]+/u;
const STILL_WORD = /^[\p{L}\p{N}_$]*$/u;

function listSource(completions: CodeCompletion[]) {
  const options: Completion[] = completions.map(({ label, kind, detail }) => ({ label, detail, type: kind && KINDS[kind] }));
  return (context: CompletionContext): CompletionResult | null => {
    const word = context.matchBefore(WORD);
    if (!word && !context.explicit) return null;
    return { from: word?.from ?? context.pos, options, validFor: STILL_WORD };
  };
}

export function completionExtensions(
  language: string | undefined,
  completions: CodeCompletion[] | undefined,
  schema: Record<string, string[]> | undefined,
): Extension[] {
  const extensions: Extension[] = [];
  if (completions?.length) {
    const data = [{ autocomplete: listSource(completions) }];
    extensions.push(EditorState.languageData.of(() => data));
  }
  const dialect = SQL_DIALECTS[language?.toLowerCase() ?? ''];
  if (dialect && schema) {
    // The source of lang-sql knows aliases: "u." after "from users u" lists the columns of users.
    extensions.push(dialect.language.data.of({ autocomplete: schemaCompletionSource({ dialect, schema }) }));
  }
  return extensions;
}
