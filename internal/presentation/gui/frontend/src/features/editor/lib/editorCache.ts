import type { EditorState } from '@codemirror/state';

export interface EditorCursorStats {
  line: number;
  col: number;
  selectedChars: number;
  cursorCount: number;
}

export interface DocumentIndentMeta {
  indentMode: 'spaces' | 'tabs';
  tabSize: 2 | 4;
  eol: 'LF' | 'CRLF';
}

export interface CachedEditorTab {
  state: EditorState;
  scrollTop: number;
  scrollLeft: number;
  savedAt: number;
}

const MAX_CACHED_TABS = 40;
const editorTabCache = new Map<string, CachedEditorTab>();

export function makeEditorCacheKey(scope: string, filePath: string): string {
  return `${scope}::${filePath}`;
}

export function getCachedEditorTab(scope: string, filePath: string): CachedEditorTab | undefined {
  const key = makeEditorCacheKey(scope, filePath);
  const entry = editorTabCache.get(key);
  if (entry) {
    entry.savedAt = Date.now();
  }
  return entry;
}

export function saveCachedEditorTab(
  scope: string,
  filePath: string,
  state: EditorState,
  scrollTop: number,
  scrollLeft: number,
): void {
  const key = makeEditorCacheKey(scope, filePath);
  editorTabCache.set(key, { state, scrollTop, scrollLeft, savedAt: Date.now() });
  if (editorTabCache.size > MAX_CACHED_TABS) {
    let oldestKey: string | null = null;
    let oldestTime = Infinity;
    for (const [k, v] of editorTabCache.entries()) {
      if (v.savedAt < oldestTime) {
        oldestTime = v.savedAt;
        oldestKey = k;
      }
    }
    if (oldestKey) editorTabCache.delete(oldestKey);
  }
}

export function evictCachedEditorTab(scope: string, filePath: string): void {
  editorTabCache.delete(makeEditorCacheKey(scope, filePath));
}

export function evictCachedEditorScope(scope: string): void {
  const prefix = `${scope}::`;
  for (const key of Array.from(editorTabCache.keys())) {
    if (key.startsWith(prefix)) {
      editorTabCache.delete(key);
    }
  }
}

/**
 * Inspects up to the first 120 lines of text to infer whether the file uses
 * Tabs or Spaces (2 vs 4) and LF vs CRLF line endings.
 */
export function detectDocumentMeta(content: string, filePath = ''): DocumentIndentMeta {
  const eol: 'LF' | 'CRLF' = content.includes('\r\n') ? 'CRLF' : 'LF';
  const lines = content.split(/\r?\n/, 120);
  let tabLines = 0;
  let space2Lines = 0;
  let space4Lines = 0;

  for (const line of lines) {
    if (!line || line.trim().length === 0) continue;
    if (line.startsWith('\t')) {
      tabLines++;
      continue;
    }
    const match = line.match(/^( +)\S/);
    if (match) {
      const len = match[1].length;
      if (len === 2 || (len % 2 === 0 && len % 4 !== 0)) {
        space2Lines++;
      } else if (len >= 4 && len % 4 === 0) {
        space4Lines++;
      }
    }
  }

  const lower = filePath.toLowerCase();
  if (tabLines > space2Lines + space4Lines || (tabLines === 0 && space2Lines === 0 && space4Lines === 0 && (lower.endsWith('.go') || lower.endsWith('makefile')))) {
    return { indentMode: 'tabs', tabSize: 4, eol };
  }
  if (space2Lines > space4Lines) {
    return { indentMode: 'spaces', tabSize: 2, eol };
  }
  if (space4Lines > space2Lines) {
    return { indentMode: 'spaces', tabSize: 4, eol };
  }
  // Sensible language defaults when file is empty or unindented.
  if (lower.endsWith('.py') || lower.endsWith('.php') || lower.endsWith('.rs') || lower.endsWith('.java')) {
    return { indentMode: 'spaces', tabSize: 4, eol };
  }
  return { indentMode: 'spaces', tabSize: 2, eol };
}

/**
 * Lightweight fuzzy path scorer for Quick Open (Cmd+P).
 * Higher score = better match; returns -1 if query characters don't appear in order.
 */
export function fuzzyScorePath(filePath: string, rawQuery: string): number {
  const query = rawQuery.trim().toLowerCase();
  if (!query) return 1;

  const target = filePath.toLowerCase();
  const baseStart = target.lastIndexOf('/') + 1;
  const base = target.slice(baseStart);

  // Exact basename prefix gets highest priority.
  if (base === query) return 10_000;
  if (base.startsWith(query)) return 5_000 - base.length;
  const baseIdx = base.indexOf(query);
  if (baseIdx >= 0) return 3_000 - baseIdx * 10 - filePath.length * 0.1;

  // Subsequence fuzzy match across full path with boundary bonuses.
  let qi = 0;
  let score = 0;
  let consecutive = 0;
  for (let ti = 0; ti < target.length && qi < query.length; ti++) {
    if (target[ti] === query[qi]) {
      qi++;
      consecutive++;
      score += 10 + consecutive * 6;
      if (ti >= baseStart) score += 8;
      if (ti === 0 || target[ti - 1] === '/' || target[ti - 1] === '_' || target[ti - 1] === '-' || target[ti - 1] === '.') {
        score += 15;
      }
    } else {
      consecutive = 0;
    }
  }
  if (qi < query.length) return -1;
  return score - filePath.length * 0.2;
}
