import { SETTINGS_PREFS_STORAGE_KEY } from './appearance';

export type DesktopNotifyWhen = 'always' | 'unfocused' | 'never';

export type DesktopNotificationCategory = 'bot_reply' | 'approval' | 'bot_done' | 'ci_failed';

export interface DesktopNotificationPrefs {
  notifyWhen: DesktopNotifyWhen;
  notifySound: boolean;
  notifyBotReplies: boolean;
  notifyApprovals: boolean;
  notifyBotDone: boolean;
  notifyCIFailed: boolean;
}

export const DEFAULT_DESKTOP_NOTIFICATION_PREFS: DesktopNotificationPrefs = {
  notifyWhen: 'always',
  notifySound: true,
  notifyBotReplies: true,
  notifyApprovals: true,
  notifyBotDone: true,
  notifyCIFailed: true,
};

export const CONDUIT_PREFS_CHANGED_EVENT = 'conduit:prefs-changed';

export function loadDesktopNotificationPrefs(): DesktopNotificationPrefs {
  if (typeof window === 'undefined') return DEFAULT_DESKTOP_NOTIFICATION_PREFS;
  try {
    const raw = window.localStorage.getItem(SETTINGS_PREFS_STORAGE_KEY);
    if (!raw) return DEFAULT_DESKTOP_NOTIFICATION_PREFS;
    const parsed = JSON.parse(raw) as Partial<DesktopNotificationPrefs>;
    const notifyWhen: DesktopNotifyWhen =
      parsed.notifyWhen === 'always' || parsed.notifyWhen === 'unfocused' || parsed.notifyWhen === 'never'
        ? parsed.notifyWhen
        : DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyWhen;
    return {
      notifyWhen,
      notifySound: parsed.notifySound ?? DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifySound,
      notifyBotReplies: parsed.notifyBotReplies ?? DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyBotReplies,
      notifyApprovals: parsed.notifyApprovals ?? DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyApprovals,
      notifyBotDone: parsed.notifyBotDone ?? DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyBotDone,
      notifyCIFailed: parsed.notifyCIFailed ?? DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyCIFailed,
    };
  } catch {
    return DEFAULT_DESKTOP_NOTIFICATION_PREFS;
  }
}

/**
 * Pure deterministic policy deciding whether a desktop notification should fire
 * given the user's preferences, event category, and current window focus state.
 */
export function shouldDispatchDesktopNotification(
  prefs: DesktopNotificationPrefs,
  category: DesktopNotificationCategory,
  isWindowFocused: boolean,
): boolean {
  if (prefs.notifyWhen === 'never') {
    return false;
  }
  if (prefs.notifyWhen === 'unfocused' && isWindowFocused) {
    return false;
  }
  switch (category) {
    case 'bot_reply':
      return prefs.notifyBotReplies;
    case 'approval':
      return prefs.notifyApprovals;
    case 'bot_done':
      return prefs.notifyBotDone;
    case 'ci_failed':
      return prefs.notifyCIFailed;
    default:
      return false;
  }
}

export function isAppWindowFocused(): boolean {
  if (typeof document === 'undefined') return false;
  const visible = document.visibilityState === 'visible';
  const focused = typeof document.hasFocus === 'function' ? document.hasFocus() : true;
  return visible && focused;
}

export interface DesktopNotificationMessage {
  title: string;
  subtitle?: string;
  body: string;
  playSound?: boolean;
}

/**
 * Sends a native OS notification through Wails when running in Conduit Desktop,
 * falling back to the standard Browser Notification API when running in a browser/PWA.
 */
export async function dispatchDesktopNotification(
  msg: DesktopNotificationMessage,
  options?: { requestBrowserPermission?: boolean },
): Promise<boolean> {
  if (typeof window === 'undefined') return false;

  // 1. Native Wails Desktop bridge (macOS Notification Center / Linux notify-send / Windows toast).
  const nativeSend = window.go?.main?.App?.SendDesktopNotification;
  if (nativeSend) {
    try {
      await nativeSend(msg.title, msg.subtitle ?? '', msg.body, msg.playSound ?? true);
      return true;
    } catch {
      return false;
    }
  }

  // 2. Browser / PWA Notification API fallback.
  if (typeof Notification === 'undefined') return false;
  let perm = Notification.permission;
  if (perm === 'default' && options?.requestBrowserPermission) {
    try {
      perm = await Notification.requestPermission();
    } catch {
      return false;
    }
  }
  if (perm !== 'granted') return false;

  try {
    const fullBody = msg.subtitle ? `${msg.subtitle} — ${msg.body}` : msg.body;
    new Notification(msg.title, {
      body: fullBody,
      icon: '/icon-192.png',
      silent: msg.playSound === false,
    });
    return true;
  } catch {
    return false;
  }
}
