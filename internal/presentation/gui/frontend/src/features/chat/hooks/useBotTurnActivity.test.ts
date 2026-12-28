import { describe, expect, it } from 'vitest';
import { botTurnActivityReducer, INITIAL_BOT_TURN_ACTIVITY_STATE } from './useBotTurnActivity';

describe('botTurnActivityReducer', () => {
  it('tracks bot turn lifecycle from thinking to tool to writing and clears on completion', () => {
    let state = botTurnActivityReducer(INITIAL_BOT_TURN_ACTIVITY_STATE, {
      type: 'started',
      conversationId: 'c1',
      botId: 'architect',
      now: 100,
    });
    expect(state.active.c1).toHaveLength(1);
    expect(state.active.c1[0].phase).toBe('thinking');

    state = botTurnActivityReducer(state, {
      type: 'activity',
      conversationId: 'c1',
      botId: 'architect',
      phase: 'tool',
      detail: 'Read',
      now: 200,
    });
    expect(state.active.c1[0].phase).toBe('tool');
    expect(state.active.c1[0].detail).toBe('Read');
    expect(state.active.c1[0].startedAt).toBe(100);

    state = botTurnActivityReducer(state, {
      type: 'activity',
      conversationId: 'c1',
      botId: 'architect',
      phase: 'writing',
      now: 300,
    });
    expect(state.active.c1[0].phase).toBe('writing');
    expect(state.active.c1[0].detail).toBeUndefined();

    state = botTurnActivityReducer(state, { type: 'completed', conversationId: 'c1', botId: 'architect' });
    expect(state.active.c1).toBeUndefined();
  });

  it('tracks multiple parallel bots and records turn failure error cleanly', () => {
    let state = botTurnActivityReducer(INITIAL_BOT_TURN_ACTIVITY_STATE, {
      type: 'started',
      conversationId: 'c1',
      botId: 'architect',
      now: 100,
    });
    state = botTurnActivityReducer(state, {
      type: 'started',
      conversationId: 'c1',
      botId: 'assistant',
      now: 150,
    });
    expect(state.active.c1.map((b) => b.botId)).toEqual(['architect', 'assistant']);

    state = botTurnActivityReducer(state, {
      type: 'completed',
      conversationId: 'c1',
      botId: 'assistant',
      failedError: 'no local harness mapping configured',
      now: 200,
    });
    expect(state.active.c1.map((b) => b.botId)).toEqual(['architect']);
    expect(state.lastError.c1?.error).toBe('no local harness mapping configured');

    state = botTurnActivityReducer(state, { type: 'clear_error', conversationId: 'c1' });
    expect(state.lastError.c1).toBeUndefined();
  });

  it('tracks unread badges, snippets, and optimistic stop clearing cleanly', () => {
    let state = botTurnActivityReducer(INITIAL_BOT_TURN_ACTIVITY_STATE, {
      type: 'started',
      conversationId: 'home-kyle',
      botId: 'kyle',
      mode: 'global_home',
      dmBotId: 'kyle',
      now: 100,
    });
    state = botTurnActivityReducer(state, {
      type: 'completed',
      conversationId: 'home-kyle',
      botId: 'kyle',
      unreadBotId: 'kyle',
      botSnippet: 'Found a real bug in PR #1',
      now: 200,
    });
    expect(state.botUnreadCounts.kyle).toBe(1);
    expect(state.botLastSnippet.kyle).toBe('Found a real bug in PR #1');

    state = botTurnActivityReducer(state, { type: 'mark_bot_read', botId: 'kyle' });
    expect(state.botUnreadCounts.kyle).toBeUndefined();

    state = botTurnActivityReducer(state, {
      type: 'started',
      conversationId: 'conv-t1',
      botId: 'coder',
      mode: 'group',
      projectId: 'p1',
      baseThreadId: 't1',
      now: 300,
    });
    expect(state.active['conv-t1']).toHaveLength(1);
    state = botTurnActivityReducer(state, { type: 'clear_conversation', conversationId: 'conv-t1' });
    expect(state.active['conv-t1']).toBeUndefined();

    state = botTurnActivityReducer(state, {
      type: 'completed',
      conversationId: 'conv-t1',
      botId: 'coder',
      unreadThreadKey: 'p1:t1',
    });
    expect(state.threadUnreadCounts['p1:t1']).toBe(1);
    state = botTurnActivityReducer(state, { type: 'mark_thread_read', threadKey: 'p1:t1' });
    expect(state.threadUnreadCounts['p1:t1']).toBeUndefined();
  });

  it('keeps a long-running task when many short ones finish after it', () => {
    let state = INITIAL_BOT_TURN_ACTIVITY_STATE;
    const update = (taskId: string, status: 'running' | 'completed', now: number) => {
      state = botTurnActivityReducer(state, {
        type: 'task_updated', conversationId: 'c1', botId: 'coder', taskId, kind: 'background_command', title: taskId, status, now,
      });
    };
    update('long', 'running', 1);
    for (let i = 0; i < 20; i += 1) {
      update(`short-${i}`, 'running', 10 + i);
      update(`short-${i}`, 'completed', 10 + i);
    }
    const tasks = state.tasks.c1;
    expect(tasks).toHaveLength(16);
    expect(tasks[0]).toMatchObject({ taskId: 'long', status: 'running', startedAt: 1 });
    expect(tasks[1].taskId).toBe('short-5');
  });
});
