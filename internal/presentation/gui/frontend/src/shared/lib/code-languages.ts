import type { Extension } from '@codemirror/state';
import { go } from '@codemirror/lang-go';
import { javascript } from '@codemirror/lang-javascript';
import { python } from '@codemirror/lang-python';
import { json } from '@codemirror/lang-json';
import { markdown } from '@codemirror/lang-markdown';
import { css } from '@codemirror/lang-css';
import { html } from '@codemirror/lang-html';
import { sql } from '@codemirror/lang-sql';
import { rust } from '@codemirror/lang-rust';
import { yaml } from '@codemirror/lang-yaml';
import { php } from '@codemirror/lang-php';

/** CodeMirror languages by name, for the file editor and for `CodeEditor`. */
export const codeLanguages: Record<string, () => Extension> = {
  go: () => go(),
  typescript: () => javascript({ typescript: true }),
  tsx: () => javascript({ typescript: true, jsx: true }),
  javascript: () => javascript(),
  jsx: () => javascript({ jsx: true }),
  python: () => python(),
  json: () => json(),
  markdown: () => markdown(),
  css: () => css(),
  html: () => html(),
  sql: () => sql(),
  rust: () => rust(),
  yaml: () => yaml(),
  php: () => php(),
};
