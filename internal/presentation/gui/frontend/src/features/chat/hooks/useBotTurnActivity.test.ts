import { describe, expect, it } from 'vitest';
import { botTurnActivityReducer } from './useBotTurnActivity';

describe('botTurnActivityReducer', () => {
  it('tracks bot turn lifecycle from thinking to tool to writing and clears on completion', () => {
    let state = botTurnActivityReducer({}, { type: 'started', conversationId: 'c1', botId: 'architect', now: 100 });
    expect(state.c1).toHaveLength(1);
    expect(state.c1[0].phase).toBe('thinking');

    state = botTurnActivityReducer(state, {
      type: 'activity',
      conversationId: 'c1',
      botId: 'architect',
      phase: 'tool',
      detail: 'Read',
      now: 200,
    });
    expect(state.c1[0].phase).toBe('tool');
    expect(state.c1[0].detail).toBe('Read');
    expect(state.c1[0].startedAt).toBe(100);

    state = botTurnActivityReducer(state, {
      type: 'activity',
      conversationId: 'c1',
      botId: 'architect',
      phase: 'writing',
      now: 300,
    });
    expect(state.c1[0].phase).toBe('writing');
    expect(state.c1[0].detail).toBeUndefined();

    state = botTurnActivityReducer(state, { type: 'completed', conversationId: 'c1', botId: 'architect' });
    expect(state.c1).toBeUndefined();
  });

  it('tracks multiple parallel bots in the same conversation independently', () => {
    let state = botTurnActivityReducer({}, { type: 'started', conversationId: 'c1', botId: 'architect', now: 100 });
    state = botTurnActivityReducer(state, { type: 'started', conversationId: 'c1', botId: 'coder', now: 150 });
    expect(state.c1.map((b) => b.botId)).toEqual(['architect', 'coder']);

    state = botTurnActivityReducer(state, { type: 'completed', conversationId: 'c1', botId: 'architect' });
    expect(state.c1.map((b) => b.botId)).toEqual(['coder']);
  });
});
