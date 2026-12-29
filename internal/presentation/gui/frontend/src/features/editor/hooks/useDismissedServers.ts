import { useState } from 'react';

const STORAGE_KEY = 'conduit:dismissed-language-servers';

function readDismissed(): string[] {
  try {
    const saved: unknown = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? '[]');
    return Array.isArray(saved) ? saved.filter((id) => typeof id === 'string') : [];
  } catch {
    return [];
  }
}

export function useDismissedServers() {
  const [dismissed, setDismissed] = useState(readDismissed);
  return {
    isDismissed: (id: string) => dismissed.includes(id),
    dismiss: (id: string) => {
      // Another open editor may have closed a notice since this one was opened.
      const next = [...new Set([...readDismissed(), id])];
      setDismissed(next);
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
      } catch {
        // Without storage it stays closed until the editor is opened again.
      }
    },
  };
}
