import { describe, expect, it } from 'vitest';
import {
  classifyDaemonNotification,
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

  it('classifies needs-your-input replies, completed tasks, conflicts, rate limits, and PR CI changes', () => {
    const bots = { kyle: 'Kyle', coder: 'Coder' };

    const question = classifyDaemonNotification(
      'chat.bot_turn_completed',
      { bot_id: 'kyle', status: 'completed', conversation_id: 'c1', snippet: 'Искаш ли да пусна миграцията?' },
      bots,
    );
    expect(question?.category).toBe('approval');
    expect(question?.title).toBe('Kyle needs your input');

    const reply = classifyDaemonNotification(
      'chat.bot_turn_completed',
      { bot_id: 'coder', status: 'completed', conversation_id: 'c2', snippet: 'All tests are green.' },
      bots,
    );
    expect(reply?.category).toBe('bot_reply');
    expect(reply?.title).toBe('Coder');

    const doneCard = classifyDaemonNotification('kanban.card_moved', {
      card_id: 'card_1',
      title: 'CON-22 Tailscale PWA',
      column: 'done',
    });
    expect(doneCard?.category).toBe('bot_done');
    expect(doneCard?.title).toBe('Task completed');

    const conflict = classifyDaemonNotification('worktree.conflict', {
      worktree_id: 'wt_1',
      branch: 'feature/auth',
    });
    expect(conflict?.category).toBe('approval');
    expect(conflict?.title).toContain('Merge conflict');

    const ciPass = classifyDaemonNotification('pr.updated', {
      number: '44',
      title: 'Tailscale Remote PWA',
      ci_status: 'passing',
    });
    expect(ciPass?.category).toBe('ci_failed');
    expect(ciPass?.title).toBe('PR #44 checks passed');
  });
});
