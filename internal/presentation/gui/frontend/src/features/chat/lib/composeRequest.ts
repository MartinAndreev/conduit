let waiting: string | null = null;
const listeners = new Set<() => void>();

/** Puts text in the message box, also when the chat is not open yet. The human sends it. */
export function composeInChat(text: string): void {
  waiting = waiting === null ? text : `${waiting}\n${text}`;
  for (const listener of listeners) listener();
}

/** Gives the waiting text to one message box only. */
export function takeComposeRequest(): string | null {
  const text = waiting;
  waiting = null;
  return text;
}

export function onComposeRequest(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
