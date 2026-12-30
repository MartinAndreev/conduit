import { SETTINGS_PREFS_STORAGE_KEY } from './appearance';

export type DesktopNotifyWhen = 'always' | 'unfocused' | 'never';

export type DesktopNotificationCategory = 'bot_reply' | 'approval' | 'bot_done' | 'ci_failed' | 'plugin';

export interface DesktopNotificationPrefs {
  notifyWhen: DesktopNotifyWhen;
  notifySound: boolean;
  notifyBotReplies: boolean;
  notifyApprovals: boolean;
  notifyBotDone: boolean;
  notifyCIFailed: boolean;
  notifyPlugins: boolean;
}

export const DEFAULT_DESKTOP_NOTIFICATION_PREFS: DesktopNotificationPrefs = {
  notifyWhen: 'always',
  notifySound: true,
  notifyBotReplies: true,
  notifyApprovals: true,
  notifyBotDone: true,
  notifyCIFailed: true,
  notifyPlugins: true,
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
      notifyPlugins: parsed.notifyPlugins ?? DEFAULT_DESKTOP_NOTIFICATION_PREFS.notifyPlugins,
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
    case 'plugin':
      return prefs.notifyPlugins;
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

export interface ClassifiedDesktopNotification {
  category: DesktopNotificationCategory;
  dedupeKey: string;
  title: string;
  subtitle: string;
  body: string;
}

const NEEDS_USER_RE =
  /(\?\s*$|need(?:s)? your|waiting for (?:you|your)|please confirm|blocked|cannot proceed|искаш ли|може ли|потвърди|трябва ми|чакам|блокиран|кажи (?:ми|как))/i;

function payloadString(payload: Record<string, unknown>, key: string): string {
  const val = payload[key];
  return typeof val === 'string' ? val.trim() : '';
}

/**
 * Pure deterministic classifier that turns live Conduit daemon WebSocket events
 * into human-friendly desktop notifications (needs-you prompts, completed tasks,
 * approvals, merge conflicts, rate limits, PR/CI status, and bot replies).
 */
export function classifyDaemonNotification(
  kind: string,
  payload: Record<string, unknown> | undefined,
  botNames: Record<string, string> = {},
): ClassifiedDesktopNotification | null {
  const p = payload ?? {};
  const str = (key: string) => payloadString(p, key);

  if (kind === 'chat.bot_turn_completed') {
    const botId = str('bot_id');
    const botName = botNames[botId] || botId || 'Conduit Bot';
    const status = str('status');
    const convId = str('conversation_id');
    const mode = str('mode');
    const sub = mode === 'global_home' ? 'Direct message' : 'Thread';
    if (status === 'completed') {
      const snippet = str('snippet') || 'Finished responding';
      const needsInput = NEEDS_USER_RE.test(snippet);
      return {
        category: needsInput ? 'approval' : 'bot_reply',
        dedupeKey: `bot_reply:${convId}:${botId}`,
        title: needsInput ? `${botName} needs your input` : botName,
        subtitle: sub,
        body: snippet,
      };
    }
    if (status === 'failed') {
      const errMsg = str('error') || 'Bot turn failed';
      return {
        category: 'bot_done',
        dedupeKey: `bot_fail:${convId}:${botId}`,
        title: `${botName} failed`,
        subtitle: sub,
        body: errMsg,
      };
    }
    return null;
  }

  if (kind === 'approval.created') {
    const id = str('id') || str('approval_id') || str('tool_name');
    const botId = str('bot_id');
    const botName = botNames[botId] || botId || 'Bot';
    const summary = str('summary') || str('tool_name') || 'Action waiting for your approval';
    return {
      category: 'approval',
      dedupeKey: `approval:${id}`,
      title: 'Needs your approval',
      subtitle: botName,
      body: summary,
    };
  }

  if (kind === 'worktree.conflict') {
    const id = str('worktree_id') || str('id') || str('branch');
    const branch = str('branch') || str('branch_name') || 'worktree';
    return {
      category: 'approval',
      dedupeKey: `wt_conflict:${id}`,
      title: 'Merge conflict — needs your attention',
      subtitle: branch,
      body: str('summary') || str('error') || 'A worktree merge hit conflicts and needs resolution.',
    };
  }

  if (kind === 'chat.bot_rate_limited') {
    const botId = str('bot_id');
    const botName = botNames[botId] || botId || 'Bot';
    return {
      category: 'approval',
      dedupeKey: `rate_limit:${botId}`,
      title: `${botName} hit a rate limit`,
      subtitle: 'Needs attention',
      body: str('reason') || str('error') || 'Bot paused due to provider quota or rate limit.',
    };
  }

  if (kind === 'kanban.card_moved') {
    const col = (str('column') || str('to_column') || str('status')).toLowerCase();
    if (col === 'done' || col === 'completed' || col === 'review' || col === 'in_review') {
      const id = str('card_id') || str('id') || str('title');
      const title = str('title') || 'Task';
      const isDone = col === 'done' || col === 'completed';
      return {
        category: 'bot_done',
        dedupeKey: `kanban:${id}:${col}`,
        title: isDone ? 'Task completed' : 'Task ready for review',
        subtitle: 'Kanban Board',
        body: title,
      };
    }
    return null;
  }

  if (kind === 'pm.story_updated') {
    const status = str('status').toLowerCase();
    if (status === 'done' || status === 'completed' || status === 'in_review' || status === 'review') {
      const id = str('story_id') || str('id') || str('key');
      const title = str('title') || str('key') || 'Story';
      const isDone = status === 'done' || status === 'completed';
      return {
        category: 'bot_done',
        dedupeKey: `story:${id}:${status}`,
        title: isDone ? 'Story completed' : 'Story ready for review',
        subtitle: str('key') || 'Tasks',
        body: title,
      };
    }
    return null;
  }

  if (kind === 'pr.updated') {
    const ci = (str('ci_status') || str('ci_state') || str('overall_ci')).toLowerCase();
    const prNum = str('number') || str('pr_number') || str('id');
    const prTitle = str('title') || (prNum ? `PR #${prNum}` : 'Pull Request');
    if (ci === 'failing' || ci === 'failed' || ci === 'failure') {
      return {
        category: 'ci_failed',
        dedupeKey: `pr_ci:${prNum}:fail`,
        title: prNum ? `CI failed on PR #${prNum}` : 'CI pipeline failed',
        subtitle: 'Pull Request',
        body: prTitle,
      };
    }
    if (ci === 'passing' || ci === 'success') {
      return {
        category: 'ci_failed',
        dedupeKey: `pr_ci:${prNum}:pass`,
        title: prNum ? `PR #${prNum} checks passed` : 'PR checks passed',
        subtitle: 'Ready for review',
        body: prTitle,
      };
    }
    return null;
  }

  if (kind === 'automation.execution_recorded' || kind === 'schedule.run_recorded') {
    const id = str('id') || str('rule_id') || str('schedule_id') || kind;
    const name = str('rule_name') || str('schedule_name') || 'Automation';
    const status = str('status') || 'completed';
    const summary = str('summary') || str('error') || `Run ${status}`;
    return {
      category: 'bot_done',
      dedupeKey: `auto:${id}`,
      title: `${name} (${status})`,
      subtitle: 'Conduit Automation',
      body: summary,
    };
  }

  if (kind === 'watcher.triggered') {
    const id = str('id') || 'watcher';
    const wKind = str('kind');
    const botId = str('target_bot_id');
    const botName = botNames[botId] || botId || 'Bot';
    const detail = str('detail') || str('prompt') || 'Watcher triggered';
    const prNum = p['pr_number'];
    const title =
      wKind === 'pr_ci' && prNum
        ? `PR #${String(prNum)} watcher triggered`
        : wKind === 'timer'
          ? `Timer woke ${botName}`
          : `Watcher woke ${botName}`;
    return {
      category: wKind === 'pr_ci' ? 'ci_failed' : 'bot_done',
      dedupeKey: `watcher:${id}`,
      title,
      subtitle: botName,
      body: detail,
    };
  }

  if (kind === 'plugin.notification') {
    const title = str('title');
    if (!title) return null;
    const name = str('plugin_name') || str('plugin_id');
    return {
      category: 'plugin',
      dedupeKey: `plugin:${str('plugin_id')}:${title}:${str('text')}`,
      // Not every system shows the subtitle, and a plugin must not look like Conduit.
      title: `${name}: ${title}`,
      subtitle: '',
      body: str('text'),
    };
  }

  if (kind === 'notification.created') {
    const notifKind = str('kind').toLowerCase();
    if (notifKind.includes('approval')) {
      return null;
    }
    const id = str('id') || notifKind || 'notif';
    const title = str('title') || 'Conduit';
    const body = str('body') || str('summary') || title;
    const category: DesktopNotificationCategory = notifKind.includes('ci') ? 'ci_failed' : 'bot_done';
    return {
      category,
      dedupeKey: `notif:${id}`,
      title,
      subtitle: '',
      body,
    };
  }

  return null;
}

/** Asks for permission if the system has not asked yet. In a browser, call it from a click. */
export async function allowDesktopNotifications(): Promise<void> {
  if (typeof window === 'undefined') return;
  const app = window.go?.main?.App;
  if (app) {
    await app.AllowDesktopNotifications?.();
    return;
  }
  if (typeof Notification === 'undefined') throw new Error('This browser does not show notifications.');
  const permission =
    Notification.permission === 'default' ? await Notification.requestPermission() : Notification.permission;
  if (permission !== 'granted') throw new Error('This browser blocks notifications from Conduit.');
}

/**
 * Sends a native OS notification through Wails when running in Conduit Desktop,
 * falling back to the standard Browser Notification API when running in a browser/PWA.
 * Rejects with the reason when the system does not take it, for example without permission.
 */
export async function dispatchDesktopNotification(msg: DesktopNotificationMessage): Promise<void> {
  if (typeof window === 'undefined') return;

  const nativeSend = window.go?.main?.App?.SendDesktopNotification;
  if (nativeSend) {
    await nativeSend(msg.title, msg.subtitle ?? '', msg.body, msg.playSound ?? true);
    return;
  }

  if (typeof Notification === 'undefined') throw new Error('This browser does not show notifications.');
  if (Notification.permission !== 'granted') throw new Error('This browser blocks notifications from Conduit.');
  new Notification(msg.title, {
    body: msg.subtitle ? `${msg.subtitle} — ${msg.body}` : msg.body,
    icon: '/icon-192.png',
    silent: msg.playSound === false,
  });
}
