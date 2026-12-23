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
});
