export interface ParsedBrowserContext {
  kind: 'annotation' | 'screenshot';
  label: string;
  url: string;
  host: string;
  viewport: string;
  selector: string;
  raw: string;
}

export interface SplitMessageContent {
  note: string;
  browserContext: ParsedBrowserContext | null;
}

const CONTEXT_HEADER_RE =
  /(?:^|\n)(> \*\*(Browser Element Annotation|Browser Screenshot)\*\* · `([^`]+)` · Viewport `([^`]+)`)/;

const SELECTOR_LINE_RE = /^- \*\*Selector:\*\* `([^`]+)`/m;

function hostFromUrl(rawUrl: string): string {
  try {
    const parsed = new URL(rawUrl);
    return parsed.host || rawUrl;
  } catch {
    return rawUrl;
  }
}

/**
 * Separates the human-authored note from the machine-generated browser
 * diagnostic packet so chat bubbles stay clean while keeping the full context
 * available to bots and optionally expandable by the user.
 */
export function splitBrowserContext(content: string): SplitMessageContent {
  if (!content) {
    return { note: '', browserContext: null };
  }
  const match = CONTEXT_HEADER_RE.exec(content);
  if (!match || match.index === undefined) {
    return { note: content, browserContext: null };
  }

  const splitStart = content[match.index] === '\n' ? match.index + 1 : match.index;
  const note = content.slice(0, splitStart).trim();
  const raw = content.slice(splitStart).trim();
  const label = match[2];
  const url = match[3];
  const viewport = match[4];
  const selectorMatch = SELECTOR_LINE_RE.exec(raw);

  return {
    note,
    browserContext: {
      kind: label === 'Browser Element Annotation' ? 'annotation' : 'screenshot',
      label,
      url,
      host: hostFromUrl(url),
      viewport,
      selector: selectorMatch ? selectorMatch[1] : '',
      raw,
    },
  };
}
