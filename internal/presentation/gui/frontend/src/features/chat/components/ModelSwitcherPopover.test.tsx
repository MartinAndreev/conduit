import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { ModelSwitcherPopover } from './ModelSwitcherPopover';
import type { HarnessCatalogItemDTO } from '@/shared/api/types';

const CATALOG: HarnessCatalogItemDTO[] = [
  {
    id: 'claude',
    label: 'Claude Code',
    installed: true,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'max'],
    models: [
      { id: 'claude-opus-4-6', label: 'Claude Opus 4.6' },
      { id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6' },
    ],
  },
  {
    id: 'codex',
    label: 'Codex',
    installed: true,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [
      { id: 'gpt-5.4', label: 'GPT-5.4' },
      { id: 'gpt-5.3-codex', label: 'GPT-5.3 Codex' },
    ],
  },
  {
    id: 'antigravity',
    label: 'Antigravity',
    installed: true,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [{ id: 'gemini-3-pro', label: 'Gemini 3 Pro' }],
  },
];

describe('ModelSwitcherPopover', () => {
  it('says so when OpenCode listed no models instead of offering made-up ones', () => {
    render(
      <TooltipProvider>
        <ModelSwitcherPopover
          active={{ harness_id: 'opencode', provider_id: 'openai', model_id: 'openai/gpt-6' }}
          harnessesCatalog={[
            ...CATALOG,
            {
              id: 'opencode',
              label: 'OpenCode',
              installed: true,
              supports_read_only: false,
              permission_modes: [],
              models: [],
            },
          ]}
          onSelectModel={vi.fn()}
        />
      </TooltipProvider>,
    );

    const trigger = screen.getByRole('button', { name: 'Switch conversation model' });
    expect(trigger).toHaveTextContent('openai/gpt-6');
    fireEvent.click(trigger);
    expect(screen.getByText(/OpenCode did not list its models/)).toBeInTheDocument();
  });

  it('opens popover, switches harness tab, searches across harnesses, and selects model with effort', () => {
    const onSelectModel = vi.fn();
    render(
      <TooltipProvider>
        <ModelSwitcherPopover
          active={{ harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'high' }}
          defaultModel={{ harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'high' }}
          harnessesCatalog={CATALOG}
          onSelectModel={onSelectModel}
        />
      </TooltipProvider>,
    );

    const trigger = screen.getByRole('button', { name: 'Switch conversation model' });
    expect(trigger).toHaveTextContent('Claude Opus 4.6');
    expect(trigger).toHaveTextContent('High');

    fireEvent.click(trigger);
    expect(screen.getByRole('dialog', { name: 'Model and harness switcher' })).toBeInTheDocument();

    // Switch to Codex rail tab and pick GPT-5.3 Codex.
    fireEvent.click(screen.getByRole('tab', { name: 'Codex' }));
    fireEvent.click(screen.getByText('GPT-5.3 Codex'));

    expect(onSelectModel).toHaveBeenCalledWith({
      harness_id: 'codex',
      provider_id: undefined,
      model_id: 'gpt-5.3-codex',
      variant: 'high',
      speed_mode: undefined,
      context_window_tokens: undefined,
    });
  });

  it('filters across all harnesses via search and supports resetting an override', () => {
    const onSelectModel = vi.fn();
    const onResetModel = vi.fn();
    render(
      <TooltipProvider>
        <ModelSwitcherPopover
          active={{ harness_id: 'codex', model_id: 'gpt-5.3-codex', variant: 'xhigh' }}
          defaultModel={{ harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'medium' }}
          overridden
          harnessesCatalog={CATALOG}
          onSelectModel={onSelectModel}
          onResetModel={onResetModel}
        />
      </TooltipProvider>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Switch conversation model' }));

    // Cross-harness search finds Antigravity model even while Codex is selected.
    const search = screen.getByLabelText('Search models and harnesses');
    fireEvent.change(search, { target: { value: 'gemini' } });
    expect(screen.getByText('Gemini 3 Pro')).toBeInTheDocument();

    // Reset button restores bot default.
    fireEvent.click(screen.getByRole('button', { name: /reset/i }));
    expect(onResetModel).toHaveBeenCalledTimes(1);
  });

  it('applies reasoning effort changes directly via keyboard on active harness', () => {
    const onSelectModel = vi.fn();
    render(
      <TooltipProvider>
        <ModelSwitcherPopover
          active={{ harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'medium' }}
          defaultModel={{ harness_id: 'claude', model_id: 'claude-opus-4-6', variant: 'medium' }}
          harnessesCatalog={CATALOG}
          onSelectModel={onSelectModel}
        />
      </TooltipProvider>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Switch conversation model' }));
    const slider = screen.getByRole('slider', { name: 'Reasoning effort' });
    fireEvent.keyDown(slider, { key: 'ArrowRight' });

    expect(onSelectModel).toHaveBeenCalledWith({
      harness_id: 'claude',
      provider_id: undefined,
      model_id: 'claude-opus-4-6',
      variant: 'high',
      speed_mode: undefined,
      context_window_tokens: undefined,
    });
  });

  it('uses per-model effort levels (ultra/persistent) and toggles Fast/Ultrafast speed modes', () => {
    const onSelectModel = vi.fn();
    const richCatalog: HarnessCatalogItemDTO[] = [
      {
        id: 'codex',
        label: 'Codex',
        installed: true,
        supports_read_only: true,
        permission_modes: [],
        effort_levels: ['low', 'medium', 'high', 'xhigh', 'max', 'ultra', 'persistent'],
        models: [
          {
            id: 'gpt-6.3-astra',
            label: 'GPT-6.3-Astra',
            effort_levels: ['low', 'medium', 'high', 'xhigh', 'max', 'ultra', 'persistent'],
            default_effort: 'medium',
            speed_modes: [
              { id: 'fast', label: 'Fast', description: '2x speed' },
              { id: 'ultrafast', label: 'Ultrafast', description: '4x speed' },
            ],
          },
        ],
      },
    ];

    render(
      <TooltipProvider>
        <ModelSwitcherPopover
          active={{ harness_id: 'codex', model_id: 'gpt-6.3-astra', variant: 'max' }}
          defaultModel={{ harness_id: 'codex', model_id: 'gpt-6.3-astra', variant: 'medium' }}
          harnessesCatalog={richCatalog}
          onSelectModel={onSelectModel}
        />
      </TooltipProvider>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Switch conversation model' }));

    // Slider advances from max -> ultra (per-model Codex level).
    const slider = screen.getByRole('slider', { name: 'Reasoning effort' });
    fireEvent.keyDown(slider, { key: 'ArrowRight' });
    expect(onSelectModel).toHaveBeenLastCalledWith({
      harness_id: 'codex',
      provider_id: undefined,
      model_id: 'gpt-6.3-astra',
      variant: 'ultra',
      speed_mode: undefined,
      context_window_tokens: undefined,
    });

    // Clicking Ultrafast speed radio dispatches speed_mode: 'ultrafast'.
    fireEvent.click(screen.getByRole('radio', { name: /Ultrafast/i }));
    expect(onSelectModel).toHaveBeenLastCalledWith({
      harness_id: 'codex',
      provider_id: undefined,
      model_id: 'gpt-6.3-astra',
      variant: 'ultra',
      speed_mode: 'ultrafast',
      context_window_tokens: undefined,
    });

    // Clicking 400k context window preset dispatches context_window_tokens: 400_000.
    fireEvent.click(screen.getByRole('radio', { name: '400k' }));
    expect(onSelectModel).toHaveBeenLastCalledWith({
      harness_id: 'codex',
      provider_id: undefined,
      model_id: 'gpt-6.3-astra',
      variant: 'ultra',
      speed_mode: 'ultrafast',
      context_window_tokens: 400_000,
    });
  });
});
