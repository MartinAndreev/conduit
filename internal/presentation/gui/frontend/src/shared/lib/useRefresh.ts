import { useEffect, useRef, useState } from 'react';

export type RefreshState = 'idle' | 'running' | 'done';

/** One turn of `animate-spin`. The icon always finishes its turn, so a fast answer is seen too. */
const TURN_MS = 1000;
const DONE_MS = 2500;

/** Runs a refresh once at a time and says how it goes. A failure goes to `onError` and back to idle. */
export function useRefresh(action: () => unknown, onError: (error: unknown) => void) {
  const [state, setState] = useState<RefreshState>('idle');
  const running = useRef(false);

  useEffect(() => {
    if (state !== 'done') return;
    const timer = window.setTimeout(() => setState('idle'), DONE_MS);
    return () => window.clearTimeout(timer);
  }, [state]);

  const refresh = async () => {
    if (running.current) return;
    running.current = true;
    setState('running');
    const started = performance.now();
    let next: RefreshState = 'done';
    try {
      await action();
    } catch (error) {
      next = 'idle';
      onError(error);
    }
    const elapsed = performance.now() - started;
    await new Promise((resolve) => window.setTimeout(resolve, TURN_MS - (elapsed % TURN_MS)));
    running.current = false;
    setState(next);
  };

  return { state, refresh };
}
