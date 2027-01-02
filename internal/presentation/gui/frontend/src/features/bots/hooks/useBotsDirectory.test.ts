import { describe, expect, it } from 'vitest';
import type { EffectiveBotProfile } from '@/shared/api/types';
import { mockBots } from '@/shared/test/mock-data';
import { botsDirectoryReducer, createInitialBotsDirectoryState } from './useBotsDirectory';

describe('botsDirectoryReducer', () => {
  const from = (target?: { HarnessID: string; ProviderID: string; ModelID: string }) =>
    botsDirectoryReducer(createInitialBotsDirectoryState(true), {
      type: 'apply_base_bot',
      bot: { ...mockBots[0], mapping: target && { Target: target } } as EffectiveBotProfile,
    });

  it('takes the provider of the base bot, also when it has none', () => {
    expect(from({ HarnessID: 'antigravity', ProviderID: '', ModelID: 'gemini-4-neon' })).toMatchObject({
      newHarness: 'antigravity',
      newProviderId: '',
      newModel: 'gemini-4-neon',
    });
    expect(from({ HarnessID: 'opencode', ProviderID: 'openai', ModelID: 'gpt-6' }).newProviderId).toBe('openai');
  });

  it('keeps the draft for a base bot without a model', () => {
    expect(from()).toMatchObject({ newHarness: 'claude', newProviderId: 'anthropic' });
  });
});
