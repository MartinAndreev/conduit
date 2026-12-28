import type { Extension } from '@codemirror/state';
import { codeLanguages } from '@/shared/lib/code-languages';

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
  if (langKey && codeLanguages[langKey]) {
    matched.push(codeLanguages[langKey]());
  } else if (LANGUAGE_BY_EXTENSION[ext]) {
    matched.push(codeLanguages[LANGUAGE_BY_EXTENSION[ext]]());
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
