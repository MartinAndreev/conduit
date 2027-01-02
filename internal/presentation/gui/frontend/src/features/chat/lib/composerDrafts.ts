// What is written but not sent, by chat. It lives as long as the window does, so
// that opening the settings or another chat does not lose it.
const drafts = new Map<string, string>();

export function readDraft(key: string | undefined): string {
  return (key && drafts.get(key)) || '';
}

export function keepDraft(key: string | undefined, text: string): void {
  if (!key) return;
  if (text) drafts.set(key, text);
  else drafts.delete(key);
}
