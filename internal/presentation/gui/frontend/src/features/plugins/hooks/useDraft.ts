import { useEffect, useRef, useState } from 'react';

const SETTLE_MS = 300;

/**
 * The text of a field whose owner answers later. What the user types is shown at once, and an answer that only
 * repeats something typed a moment ago is ignored, so fast typing does not lose letters or the caret. Any other
 * value from the owner replaces the text.
 */
export function useDraft(value: string | undefined, onChange: (text: string) => void) {
  const [text, setText] = useState(value ?? '');
  const sent = useRef<string[]>([]);
  const settle = useRef<number | undefined>(undefined);
  const latest = useRef(value);
  latest.current = value;

  useEffect(() => {
    if (value === undefined) return;
    const last = sent.current.length - 1;
    const echo = sent.current[last] === value ? last : sent.current.indexOf(value);
    if (echo >= 0) {
      sent.current = sent.current.slice(echo + 1);
      return;
    }
    sent.current = [];
    setText(value);
  }, [value]);

  useEffect(() => () => window.clearTimeout(settle.current), []);

  return {
    text,
    change: (next: string) => {
      sent.current.push(next);
      setText(next);
      onChange(next);
    },
    /** When the user leaves the field, it shows what the owner has, for example when it refused a letter. */
    leave: () => {
      window.clearTimeout(settle.current);
      settle.current = window.setTimeout(() => {
        sent.current = [];
        if (latest.current !== undefined) setText(latest.current);
      }, SETTLE_MS);
    },
    enter: () => window.clearTimeout(settle.current),
  };
}
