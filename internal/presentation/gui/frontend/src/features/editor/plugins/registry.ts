import { useSyncExternalStore } from 'react';
import { EditorState, type Extension } from '@codemirror/state';
import { bracketMatching } from '@codemirror/language';
import { findCodeLanguage, type CodeLanguage } from '@/shared/lib/code-languages';

/** A language from a plugin: `contributes.languages` of its manifest, with a way to get the grammar file. */
export interface PluginLanguage {
  /** Different for each language, and different again when the files of the plugin change. */
  key: string;
  name: string;
  /** With the dot, like ".zig". */
  extensions: string[];
  /** Whole file names, like "Justfile". */
  filenames: string[];
  comments?: { line?: string; block?: [open: string, close: string] };
  brackets?: Array<[open: string, close: string]>;
  /** Returns the text of the `.tmLanguage.json` file. Called when the first file of the language is opened. */
  loadGrammar: () => Promise<string>;
}

let pluginLanguages: PluginLanguage[] = [];
const listeners = new Set<() => void>();

/** Replaces the languages of all plugins. Open editors follow at once; the ones with the same key don't change. */
export function setPluginLanguages(languages: PluginLanguage[]) {
  const known = new Map(pluginLanguages.map((language) => [language.key, language]));
  pluginLanguages = languages.map((language) => known.get(language.key) ?? language);
  listeners.forEach((listener) => listener());
}

export function onPluginLanguagesChange(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** The name of the plugin language of a file, or null. The daemon doesn't know these languages and calls them "text". */
export function usePluginLanguageName(filePath: string): string | null {
  return useSyncExternalStore(onPluginLanguagesChange, () => findPluginLanguage(filePath)?.name ?? null);
}

let pluginServers = '';
const serverListeners = new Set<() => void>();

/** `state` is different whenever plugins add, change or remove language servers. Open editors then ask the daemon again. */
export function setPluginServers(state: string) {
  if (state === pluginServers) return;
  pluginServers = state;
  serverListeners.forEach((listener) => listener());
}

export function onPluginServersChange(listener: () => void): () => void {
  serverListeners.add(listener);
  return () => serverListeners.delete(listener);
}

export const getPluginServers = () => pluginServers;

/** A plugin wins over the languages of Conduit, because somebody installed it for that. */
export function resolveEditorLanguage(language?: string, filePath?: string): CodeLanguage | null {
  const plugin = filePath ? findPluginLanguage(filePath) : null;
  return plugin ? fromPlugin(plugin) : findCodeLanguage(language, filePath);
}

function findPluginLanguage(filePath: string): PluginLanguage | null {
  const fileName = filePath.split(/[\\/]/).pop() ?? '';
  const byName = pluginLanguages.find(({ filenames }) => filenames.includes(fileName));
  if (byName) return byName;

  let best: PluginLanguage | null = null;
  let bestLength = 0;
  for (const language of pluginLanguages) {
    for (const extension of language.extensions) {
      // ".blade.php" says more than ".php".
      if (extension.length > bestLength && fileName.toLowerCase().endsWith(extension.toLowerCase())) {
        best = language;
        bestLength = extension.length;
      }
    }
  }
  return best;
}

const grammars = new WeakMap<PluginLanguage, Promise<string>>();

function grammarOf(language: PluginLanguage): Promise<string> {
  let grammar = grammars.get(language);
  if (!grammar) {
    grammar = language.loadGrammar();
    grammars.set(language, grammar);
    // A failed read is tried again with the next file.
    grammar.catch(() => grammars.delete(language));
  }
  return grammar;
}

function fromPlugin(language: PluginLanguage): CodeLanguage {
  return {
    key: `plugin:${language.key}`,
    name: language.name,
    ready: null,
    load: async (onProblem) => {
      const [{ textMate }, grammar] = await Promise.all([import('../textmate/extension'), grammarOf(language)]);
      return [languageSettings(language), textMate({ grammar, onProblem })];
    },
  };
}

function languageSettings({ comments, brackets = [] }: PluginLanguage): Extension {
  const commentTokens = {
    line: comments?.line,
    block: comments?.block && { open: comments.block[0], close: comments.block[1] },
  };
  // CodeMirror matches only brackets of one character.
  const pairs = brackets.filter(([open, close]) => open.length === 1 && close.length === 1);
  return [
    comments ? EditorState.languageData.of(() => [{ commentTokens }]) : [],
    pairs.length ? bracketMatching({ brackets: pairs.flat().join('') }) : [],
  ];
}
