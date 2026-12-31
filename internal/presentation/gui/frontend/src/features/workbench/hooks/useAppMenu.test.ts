import { renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useAppMenu } from './useAppMenu';

afterEach(() => {
  delete window.go;
  delete window.runtime;
});

it('does nothing in a browser', () => {
  expect(() => renderHook(() => useAppMenu('en', { onSettings: vi.fn(), onCheckUpdates: vi.fn() }))).not.toThrow();
});

it('takes the clicks from the menu and gives it the language', () => {
  let click: (item: unknown) => void = () => {};
  const off = vi.fn();
  const SetLanguage = vi.fn(async () => {});
  window.go = { main: { App: { SetLanguage } } };
  window.runtime = {
    EventsOn: (_name, listener) => {
      click = listener;
      return off;
    },
  };
  const old = { onSettings: vi.fn(), onCheckUpdates: vi.fn() };
  const next = { onSettings: vi.fn(), onCheckUpdates: vi.fn() };
  const { rerender, unmount } = renderHook(({ locale, actions }) => useAppMenu(locale, actions), {
    initialProps: { locale: 'en' as 'en' | 'bg', actions: old },
  });
  rerender({ locale: 'bg', actions: next });
  click('settings');
  click('updates');
  expect(old.onSettings).not.toHaveBeenCalled();
  expect(next.onSettings).toHaveBeenCalledTimes(1);
  expect(next.onCheckUpdates).toHaveBeenCalledTimes(1);
  expect(SetLanguage.mock.calls).toEqual([['en'], ['bg']]);
  unmount();
  expect(off).toHaveBeenCalled();
});
