/**
 * Formats canonical approval tool arguments JSON for human inspection without
 * mutating the underlying hash-bound string. Parsing & re-stringifying decodes
 * Go's default HTML-escaped `\u0026`/`\u003c`/`\u003e` sequences cleanly while
 * preserving literal escaped sequences in strings.
 */
export function formatApprovalArgsForDisplay(canonicalArgsJSON: string | undefined | null): string {
  const raw = (canonicalArgsJSON ?? '').trim();
  if (!raw) return '{}';
  try {
    const parsed: unknown = JSON.parse(raw);
    return JSON.stringify(parsed);
  } catch {
    return raw;
  }
}

export interface ApprovalArgument {
  name: string;
  value: string;
}

/**
 * The arguments one by one, text with its real line breaks, so that a query is
 * read as it will run. Returns null when that would not show the exact values.
 */
export function listApprovalArgs(canonicalArgsJSON: string): ApprovalArgument[] | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(canonicalArgsJSON);
  } catch {
    return null;
  }
  if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
  // JavaScript rounds long numbers. The card must show what the tool will get.
  const numbers = canonicalArgsJSON.replace(/"(?:[^"\\]|\\.)*"/g, '""').match(/-?\d[\d.eE+-]*/g) ?? [];
  if (numbers.some((number) => String(Number(number)) !== number)) return null;
  return Object.entries(parsed).map(([name, value]) => ({
    name,
    value: typeof value === 'string' && !needsQuotes(value) ? value : JSON.stringify(value),
  }));
}

/** Quotes tell the text "5" from the number and an empty text from nothing. */
function needsQuotes(text: string): boolean {
  if (!text.trim()) return true;
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}
