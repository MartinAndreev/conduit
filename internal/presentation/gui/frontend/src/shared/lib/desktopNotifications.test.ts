import { describe, expect, it } from 'vitest';
import {
  DEFAULT_DESKTOP_NOTIFICATION_PREFS,
  shouldDispatchDesktopNotification,
} from './desktopNotifications';

describe('desktopNotifications policy', () => {
  it('defaults to always notifying for all categories even when focused', () => {
    expect(DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyWhen).toBe('always');
    expect(shouldDispatchDesktopNotification(DEFAULT_DESKTOP_NOTIFICATION_PREFS, 'bot_reply', true)).toBe(true);
    expect(shouldDispatchDesktopNotification(DEFAULT_DESKTOP_NOTIFICATION_PREFS, 'approval', true)).toBe(true);
    expect(shouldDispatchDesktopNotification(DEFAULT_DESKTOP_NOTIFICATION_PREFS, 'bot_done', true)).toBe(true);
    expect(shouldDispatchDesktopNotification(DEFAULT_DESKTOP_NOTIFICATION_PREFS, 'ci_failed', true)).toBe(true);
  });

  it('suppresses notifications when focused in unfocused-only mode', () => {
    const prefs = { ...DEFAULT_DESKTOP_NOTIFICATION_PREFS, notifyWhen: 'unfocused' as const };
    expect(shouldDispatchDesktopNotification(prefs, 'bot_reply', true)).toBe(false);
    expect(shouldDispatchDesktopNotification(prefs, 'bot_reply', false)).toBe(true);
  });

  it('mutes all notifications in never mode and respects per-category toggles', () => {
    const muted = { ...DEFAULT_DESKTOP_NOTIFICATION_PREFS, notifyWhen: 'never' as const };
    expect(shouldDispatchDesktopNotification(muted, 'approval', false)).toBe(false);

    const noReplies = { ...DEFAULT_DESKTOP_NOTIFICATION_PREFS, notifyBotReplies: false };
    expect(shouldDispatchDesktopNotification(noReplies, 'bot_reply', false)).toBe(false);
    expect(shouldDispatchDesktopNotification(noReplies, 'approval', false)).toBe(true);
  });
});
