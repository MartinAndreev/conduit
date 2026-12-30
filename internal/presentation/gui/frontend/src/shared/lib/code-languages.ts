import { Compartment, type Extension } from '@codemirror/state';
import type { EditorView } from '@codemirror/view';
import { LanguageDescription } from '@codemirror/language';
import { languages as bundledLanguages } from '@codemirror/language-data';
import { go } from '@codemirror/lang-go';
import { javascript } from '@codemirror/lang-javascript';
import { python } from '@codemirror/lang-python';
import { json } from '@codemirror/lang-json';
import { markdown } from '@codemirror/lang-markdown';
import { css } from '@codemirror/lang-css';
import { html } from '@codemirror/lang-html';
import { MySQL, PostgreSQL, SQLite, sql } from '@codemirror/lang-sql';
import { rust } from '@codemirror/lang-rust';
import { yaml } from '@codemirror/lang-yaml';
import { php } from '@codemirror/lang-php';

/** The languages that are always loaded. */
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
  postgresql: () => sql({ dialect: PostgreSQL }),
  mysql: () => sql({ dialect: MySQL }),
  sqlite: () => sql({ dialect: SQLite }),
  rust: () => rust(),
  yaml: () => yaml(),
  php: () => php(),
};

const LANGUAGE_BY_EXTENSION: Record<string, string> = {
  '.go': 'go',
  '.ts': 'typescript',
  '.tsx': 'tsx',
  '.js': 'javascript',
  '.mjs': 'javascript',
  '.cjs': 'javascript',
  '.jsx': 'jsx',
  '.py': 'python',
  '.rs': 'rust',
  '.json': 'json',
  '.md': 'markdown',
  '.mdx': 'markdown',
  '.yaml': 'yaml',
  '.yml': 'yaml',
  '.sql': 'sql',
  '.css': 'css',
  '.html': 'html',
  '.htm': 'html',
  '.php': 'php',
  '.phtml': 'php',
};

/** File names the bundled pack doesn't know, or gives to a rarer language. */
const BUNDLED_BY_FILE_NAME: Array<[RegExp, string]> = [
  [/^(Dockerfile|Containerfile)(\..+)?$|\.dockerfile$/i, 'Dockerfile'],
  // There is no Makefile mode. Shell has the same comments, variables and strings.
  [/^(GNU)?makefile$|\.mk$/i, 'Shell'],
  [/^\.(bash|zsh)(rc|_profile|env|_aliases)$|^\.(profile|envrc)$|\.zsh$/, 'Shell'],
  [/^\.env(\..+)?$|^\.(editorconfig|gitconfig|npmrc)$|\.(cfg|conf)$/, 'Properties files'],
  [/^(Podfile|Brewfile|Vagrantfile|Fastfile)$|\.(rake|gemspec)$/, 'Ruby'],
  [/\.m$/, 'Objective-C'],
];

export type LanguageProblem = 'too_large' | 'invalid' | 'too_slow' | 'failed';

/** Thrown by `load` when the reason is known. */
export class LanguageLoadError extends Error {
  constructor(readonly problem: LanguageProblem) {
    super(problem);
  }
}

export interface CodeLanguage {
  /** The same for the same language, so that an editor that already shows it changes nothing. */
  key: string;
  name: string;
  /** Null when the language has to be loaded first. */
  ready: Extension | null;
  /** `onProblem` is called when the language stops working later. */
  load: (onProblem: (problem: LanguageProblem) => void) => Promise<Extension>;
}

function alwaysLoaded(name: string): CodeLanguage {
  const extension = codeLanguages[name]();
  return { key: name, name, ready: extension, load: async () => extension };
}

function bundled(description: LanguageDescription): CodeLanguage {
  return {
    key: `bundled:${description.name}`,
    name: description.name,
    ready: description.support ?? null,
    load: () => description.load(),
  };
}

function findBundled(name: string, fileName: string): LanguageDescription | null {
  const special = fileName && BUNDLED_BY_FILE_NAME.find(([pattern]) => pattern.test(fileName));
  if (special) return bundledLanguages.find((language) => language.name === special[1]) ?? null;
  const lowerCaseExtension = fileName.replace(/\.[^.]+$/, (extension) => extension.toLowerCase());
  return (
    (fileName && LanguageDescription.matchFilename(bundledLanguages, lowerCaseExtension)) ||
    (name && LanguageDescription.matchLanguageName(bundledLanguages, name, false)) ||
    null
  );
}

/** Finds a language by its name, like "sql", or by the path of a file. */
export function findCodeLanguage(name?: string, filePath?: string): CodeLanguage | null {
  const key = (name ?? '').toLowerCase();
  if (Object.hasOwn(codeLanguages, key)) return alwaysLoaded(key);
  const fileName = filePath?.split(/[\\/]/).pop() ?? '';
  const byExtension = LANGUAGE_BY_EXTENSION[`.${fileName.split('.').pop()?.toLowerCase()}`];
  if (byExtension) return alwaysLoaded(byExtension);
  const description = findBundled(key, fileName);
  return description && bundled(description);
}

/**
 * The place of the language in one editor. Only this part of the editor changes when the language does, so the text, the
 * cursor and undo stay. The old language stays too until the new one has loaded.
 */
export class LanguageSlot {
  private readonly compartment = new Compartment();
  private current: string | null = null;

  /** The extension for a new editor. */
  start(language: CodeLanguage | null): Extension {
    this.current = language?.ready ? language.key : null;
    return this.compartment.of(language?.ready ?? []);
  }

  show(view: EditorView, language: CodeLanguage | null, onProblem?: (problem: LanguageProblem | null) => void) {
    const key = language?.key ?? null;
    if (key === this.current) return;
    this.current = key;
    onProblem?.(null);

    const put = (extension: Extension) => view.dispatch({ effects: this.compartment.reconfigure(extension) });
    if (!language || language.ready) {
      put(language?.ready ?? []);
      return;
    }
    const ifCurrent = (action: () => void) => {
      if (this.current === key) action();
    };
    language
      .load((problem) => ifCurrent(() => onProblem?.(problem)))
      .then(
        (extension) => ifCurrent(() => put(extension)),
        (error: unknown) =>
          ifCurrent(() => {
            put([]);
            onProblem?.(error instanceof LanguageLoadError ? error.problem : 'failed');
          }),
      );
  }
}
