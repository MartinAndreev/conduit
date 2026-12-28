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
