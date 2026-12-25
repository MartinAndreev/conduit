import hljs from 'highlight.js/lib/core';
import go from 'highlight.js/lib/languages/go';
import typescript from 'highlight.js/lib/languages/typescript';
import javascript from 'highlight.js/lib/languages/javascript';
import json from 'highlight.js/lib/languages/json';
import yaml from 'highlight.js/lib/languages/yaml';
import markdown from 'highlight.js/lib/languages/markdown';
import bash from 'highlight.js/lib/languages/bash';
import css from 'highlight.js/lib/languages/css';
import xml from 'highlight.js/lib/languages/xml';
import sql from 'highlight.js/lib/languages/sql';
import python from 'highlight.js/lib/languages/python';
import rust from 'highlight.js/lib/languages/rust';
import php from 'highlight.js/lib/languages/php';
import dockerfile from 'highlight.js/lib/languages/dockerfile';

hljs.registerLanguage('go', go);
hljs.registerLanguage('typescript', typescript);
hljs.registerLanguage('tsx', typescript);
hljs.registerLanguage('ts', typescript);
hljs.registerLanguage('javascript', javascript);
hljs.registerLanguage('jsx', javascript);
hljs.registerLanguage('js', javascript);
hljs.registerLanguage('json', json);
hljs.registerLanguage('yaml', yaml);
hljs.registerLanguage('yml', yaml);
hljs.registerLanguage('markdown', markdown);
hljs.registerLanguage('md', markdown);
hljs.registerLanguage('bash', bash);
hljs.registerLanguage('sh', bash);
hljs.registerLanguage('shell', bash);
hljs.registerLanguage('zsh', bash);
hljs.registerLanguage('css', css);
hljs.registerLanguage('html', xml);
hljs.registerLanguage('xml', xml);
hljs.registerLanguage('svg', xml);
hljs.registerLanguage('sql', sql);
hljs.registerLanguage('python', python);
hljs.registerLanguage('py', python);
hljs.registerLanguage('rust', rust);
hljs.registerLanguage('rs', rust);
hljs.registerLanguage('php', php);
hljs.registerLanguage('phtml', php);
hljs.registerLanguage('dockerfile', dockerfile);

function escapeHTML(raw: string): string {
  return raw.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

function normalizeLanguage(lang?: string): string | null {
  if (!lang) return null;
  const clean = lang.trim().toLowerCase();
  if (hljs.getLanguage(clean)) return clean;
  return null;
}

/**
 * Highlights a full file into an array of per-line safe HTML strings while
 * preserving multiline tokens (block comments, template literals, raw strings).
 */
export function highlightFileLines(content: string, language?: string): string[] {
  const rawLines = content.split('\n');
  const lang = normalizeLanguage(language);
  if (!lang || content.length > 256 * 1024) {
    return rawLines.map(escapeHTML);
  }
  try {
    const highlighted = hljs.highlight(content, { language: lang, ignoreIllegals: true }).value;
    return splitHighlightedHTMLByLines(highlighted, rawLines.length);
  } catch {
    return rawLines.map(escapeHTML);
  }
}

/**
 * Highlights a single diff line safely (HTML-escaped by highlight.js).
 */
export function highlightSingleLine(line: string, language?: string): string {
  if (!line) return '';
  const lang = normalizeLanguage(language);
  if (!lang || line.length > 4096) {
    return escapeHTML(line);
  }
  try {
    return hljs.highlight(line, { language: lang, ignoreIllegals: true }).value;
  } catch {
    return escapeHTML(line);
  }
}

// Re-balances open <span class="..."> tags across newline boundaries so each
// rendered line div receives valid self-contained HTML.
function splitHighlightedHTMLByLines(html: string, expectedLines: number): string[] {
  const parts = html.split('\n');
  const openTags: string[] = [];
  const out: string[] = [];

  for (const part of parts) {
    const prefix = openTags.join('');
    const tagRe = /<\/?span(?:\s+class="[^"]*")?>/g;
    let match: RegExpExecArray | null;
    while ((match = tagRe.exec(part)) !== null) {
      if (match[0].startsWith('</')) {
        openTags.pop();
      } else {
        openTags.push(match[0]);
      }
    }
    const suffix = '</span>'.repeat(openTags.length);
    out.push(prefix + part + suffix);
  }

  while (out.length < expectedLines) {
    out.push('');
  }
  return out;
}
