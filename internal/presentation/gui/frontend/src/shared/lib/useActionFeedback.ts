import { useCallback, useEffect, useRef, useState } from 'react';

export type ActionFeedbackStatus = 'idle' | 'saving' | 'saved' | 'error';

export function useActionFeedback(savedDurationMs = 2400) {
  const [status, setStatus] = useState<ActionFeedbackStatus>('idle');
  const [error, setError] = useState<string | null>(null);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const clearTimer = useCallback(() => {
    if (timerRef.current) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  useEffect(() => clearTimer, [clearTimer]);

  const reset = useCallback(() => {
    clearTimer();
    setStatus('idle');
    setError(null);
  }, [clearTimer]);

  const run = useCallback(
    async (action: () => void | Promise<unknown>): Promise<boolean> => {
      clearTimer();
      setStatus('saving');
      setError(null);
      try {
        await Promise.resolve(action());
        setStatus('saved');
        timerRef.current = setTimeout(() => {
          setStatus('idle');
          timerRef.current = null;
        }, savedDurationMs);
        return true;
      } catch (err) {
        setStatus('error');
        setError(err instanceof Error ? err.message : String(err));
        return false;
      }
    },
    [clearTimer, savedDurationMs],
  );

  return { status, error, run, reset };
}
