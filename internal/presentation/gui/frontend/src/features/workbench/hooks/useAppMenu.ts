import { useEffect, useRef } from 'react';
import type { Locale } from '@/shared/api/types';

const EVENT = 'app:menu';

export interface AppMenuActions {
  onSettings: () => void;
  onCheckUpdates: () => void;
}

/** The menu of the icon in the macOS menu bar, or beside the clock on other systems. The window opens by itself, and the rest is for the page. */
export function useAppMenu(locale: Locale, actions: AppMenuActions) {
  const latest = useRef(actions);
  useEffect(() => {
    latest.current = actions;
  });

  useEffect(
    () =>
      window.runtime?.EventsOn?.(EVENT, (item) => {
        if (item === 'settings') latest.current.onSettings();
        if (item === 'updates') latest.current.onCheckUpdates();
      }),
    [],
  );

  useEffect(() => {
    void window.go?.main?.App?.SetLanguage?.(locale);
  }, [locale]);
}
