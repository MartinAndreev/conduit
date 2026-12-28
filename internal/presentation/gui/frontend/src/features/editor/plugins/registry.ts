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

/**
 * Declarative CodeMirror 6 plugin extension descriptor (Spec 018).
 * Allows adding new language grammars or editor capabilities without modifying
 * the core CodeMirrorEditor component.
 */
export interface EditorPluginExtension {
  id: string;
  name: string;
  languages?: string[];
  extensions?: string[];
  create: () => Extension;
}

const builtInLanguageFactories: Record<string, () => Extension> = {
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

const customPlugins: EditorPluginExtension[] = [];

export function registerEditorPlugin(plugin: EditorPluginExtension): () => void {
  const idx = customPlugins.findIndex((p) => p.id === plugin.id);
  if (idx >= 0) {
    customPlugins[idx] = plugin;
  } else {
    customPlugins.push(plugin);
  }
  return () => {
    const cur = customPlugins.findIndex((p) => p.id === plugin.id);
    if (cur >= 0) customPlugins.splice(cur, 1);
  };
}

export function listRegisteredEditorPlugins(): EditorPluginExtension[] {
  return [...customPlugins];
}

export function resolveLanguageExtension(language?: string, filePath?: string): Extension[] {
  const langKey = (language ?? '').toLowerCase();
  const ext = filePath ? `.${filePath.split('.').pop()?.toLowerCase() ?? ''}` : '';

  const matched: Extension[] = [];
  if (langKey && builtInLanguageFactories[langKey]) {
    matched.push(builtInLanguageFactories[langKey]());
  } else if (ext === '.go') {
    matched.push(go());
  } else if (ext === '.ts') {
    matched.push(javascript({ typescript: true }));
  } else if (ext === '.tsx') {
    matched.push(javascript({ typescript: true, jsx: true }));
  } else if (ext === '.js' || ext === '.mjs' || ext === '.cjs') {
    matched.push(javascript());
  } else if (ext === '.jsx') {
    matched.push(javascript({ jsx: true }));
  } else if (ext === '.py') {
    matched.push(python());
  } else if (ext === '.rs') {
    matched.push(rust());
  } else if (ext === '.json') {
    matched.push(json());
  } else if (ext === '.md' || ext === '.mdx') {
    matched.push(markdown());
  } else if (ext === '.yaml' || ext === '.yml') {
    matched.push(yaml());
  } else if (ext === '.sql') {
    matched.push(sql());
  } else if (ext === '.css') {
    matched.push(css());
  } else if (ext === '.html' || ext === '.htm') {
    matched.push(html());
  } else if (ext === '.php' || ext === '.phtml') {
    matched.push(php());
  }

  for (const plugin of customPlugins) {
    const langMatch = !plugin.languages?.length || plugin.languages.includes(langKey);
    const extMatch = !plugin.extensions?.length || plugin.extensions.includes(ext);
    if (langMatch && extMatch) {
      matched.push(plugin.create());
    }
  }
  return matched;
}
