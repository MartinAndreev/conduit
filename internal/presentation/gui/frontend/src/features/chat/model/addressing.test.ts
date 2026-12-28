import { describe, expect, it } from 'vitest';
import { addressingChoice, decideAddressing } from './addressing';

describe('addressing', () => {
  it('reads stored settings and defaults to all', () => {
    expect(addressingChoice(null)).toEqual({ mode: 'all', botId: '' });
    expect(addressingChoice({ default_addressing: 'explicit_only' })).toEqual({ mode: 'explicit_only', botId: '' });
  });

  it('reports why a default bot cannot answer', () => {
    const choice = { mode: 'default_bot', botId: 'assistant' } as const;
    expect(decideAddressing(choice, ['assistant', 'coder'], [])).toBe('as_configured');
    expect(decideAddressing(choice, ['coder'], [])).toBe('bot_missing');
    expect(decideAddressing(choice, ['assistant', 'coder'], ['coder'])).toBe('bot_not_member');
    expect(decideAddressing({ mode: 'explicit_only', botId: 'ghost' }, [], [])).toBe('as_configured');
  });
});
