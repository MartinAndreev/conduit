import { useRef } from 'react';

interface Recall {
  /** Steps back from the newest message; 1 is the last one sent. */
  back: number;
  shown: string;
  draft: string;
}

/**
 * Arrow Up in the message box brings back what was sent, as in a terminal, and
 * Arrow Down returns to the draft. Once the text is edited, the arrows move the
 * caret again. `move` returns the text to show, or null to leave the key alone.
 */
export function useSentHistory(sent: string[]) {
  const recall = useRef<Recall | null>(null);

  return function move(key: 'ArrowUp' | 'ArrowDown', text: string, caret: number): string | null {
    const current = recall.current?.shown === text ? recall.current : null;
    recall.current = current;
    const atEdge = caret === 0 || (current !== null && caret === text.length);
    if (!atEdge) return null;
    const draft = current ? current.draft : text;
    let back = current ? current.back : 0;
    if (key === 'ArrowDown') {
      if (!current) return null;
      back -= 1;
    } else {
      if (back >= sent.length) return null;
      back += 1;
    }
    const shown = back === 0 ? draft : sent[sent.length - back];
    recall.current = back === 0 ? null : { back, shown, draft };
    return shown;
  };
}
