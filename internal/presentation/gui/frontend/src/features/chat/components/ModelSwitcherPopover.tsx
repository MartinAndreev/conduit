import { useEffect, useMemo, useRef } from 'react';
import {
  Check,
  ChevronDown,
  Gauge,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  X,
  Zap,
} from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { EffortSlider } from '@/shared/ui/effort-slider';
import { HintTooltip } from '@/shared/ui/tooltip';
import { HarnessGlyph } from '@/features/usage';
import { useModelSwitcherState } from '../hooks/useModelSwitcherState';
import { cn } from '@/shared/lib/utils';
import type {
  HarnessCatalogItemDTO,
  HarnessModelOptionDTO,
  HarnessSpeedModeDTO,
  ModelSelectionDTO,
} from '@/shared/api/types';

export interface ModelSwitcherPopoverProps {
  active?: ModelSelectionDTO | null;
  defaultModel?: ModelSelectionDTO | null;
  overridden?: boolean;
  harnessesCatalog: HarnessCatalogItemDTO[];
  switching?: boolean;
  disabled?: boolean;
  onSelectModel: (selection: ModelSelectionDTO) => void | Promise<unknown>;
  onResetModel?: () => void | Promise<unknown>;
  onRefreshHarnesses?: () => void | Promise<unknown>;
}

const HARNESS_ORDER = ['claude', 'codex', 'antigravity', 'opencode'];

const EFFORT_LABELS: Record<string, string> = {
  none: 'Off',
  minimal: 'Minimal',
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'XHigh',
  max: 'Max',
  ultra: 'Ultra',
  persistent: 'Persist',
};

const FALLBACK_CATALOG: HarnessCatalogItemDTO[] = [
  {
    id: 'claude',
    label: 'Claude',
    installed: false,
    supports_read_only: false,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh', 'max'],
    models: [
      { id: 'claude-opus-5-6', label: 'Opus 5.6', effort_levels: ['low', 'medium', 'high', 'xhigh', 'max'] },
      { id: 'claude-sonnet-5-6', label: 'Sonnet 5.6', effort_levels: ['low', 'medium', 'high', 'xhigh', 'max'] },
      { id: 'claude-haiku-5-5', label: 'Haiku 5.5', effort_levels: ['low', 'medium', 'high', 'xhigh', 'max'] },
    ],
  },
  {
    id: 'codex',
    label: 'Codex',
    installed: false,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'],
    models: [
      {
        id: 'gpt-6.3-astra',
        label: 'GPT-6.3-Astra',
        effort_levels: ['low', 'medium', 'high', 'xhigh', 'max', 'ultra', 'persistent'],
        speed_modes: [{ id: 'fast', label: 'Fast', description: '2x speed, increased usage' }],
      },
      {
        id: 'gpt-5.3-codex',
        label: 'GPT-5.3 Codex',
        effort_levels: ['low', 'medium', 'high', 'xhigh'],
      },
    ],
  },
  {
    id: 'antigravity',
    label: 'Antigravity',
    installed: false,
    supports_read_only: false,
    permission_modes: [],
    effort_levels: ['none', 'low', 'medium', 'high', 'xhigh', 'max'],
    models: [
      { id: 'gemini-neon', label: 'Gemini Neon', effort_levels: ['none', 'low', 'medium', 'high', 'xhigh', 'max'] },
      { id: 'gemini-carbon', label: 'Gemini Carbon', effort_levels: ['none', 'low', 'medium', 'high', 'xhigh', 'max'] },
    ],
  },
  {
    id: 'opencode',
    label: 'OpenCode',
    installed: false,
    supports_read_only: false,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [
      { id: 'google/gemini-2.5-pro', label: 'google/gemini-2.5-pro', provider_id: 'google' },
    ],
  },
];

const CONTEXT_WINDOW_PRESETS: Array<{ tokens: number; label: string; hint: string }> = [
  { tokens: 0, label: 'Auto', hint: 'Use provider default context window' },
  { tokens: 200_000, label: '200k', hint: 'Cap context at 200k tokens (lower token usage)' },
  { tokens: 400_000, label: '400k', hint: 'Cap context at 400k tokens (balanced)' },
  { tokens: 1_000_000, label: '1M', hint: 'Full 1M token context window' },
];

function formatContextWindowTag(tokens?: number): string {
  if (!tokens || tokens <= 0) return '';
  if (tokens >= 1_000_000) {
    return tokens % 1_000_000 === 0 ? `${tokens / 1_000_000}M` : `${(tokens / 1_000_000).toFixed(1)}M`;
  }
  return `${Math.round(tokens / 1_000)}k`;
}

function resolveContextPresetsForModel(model?: HarnessModelOptionDTO) {
  const maxWin = model?.context_window_tokens ?? 1_000_000;
  return CONTEXT_WINDOW_PRESETS.filter((p) => p.tokens === 0 || p.tokens <= maxWin);
}

function clampContextWindowForModel(tokens: number, model?: HarnessModelOptionDTO): number {
  if (!tokens || tokens <= 0) return 0;
  const maxWin = model?.context_window_tokens ?? 1_000_000;
  return tokens <= maxWin ? tokens : 0;
}

function formatEffortLabel(variant?: string): string {
  const key = (variant ?? '').trim().toLowerCase();
  return key ? (EFFORT_LABELS[key] ?? key) : '';
}

function formatSpeedLabel(speedMode?: string): string {
  const key = (speedMode ?? '').trim().toLowerCase();
  if (!key || key === 'standard' || key === 'off') return '';
  if (key === 'ultrafast') return 'Ultrafast';
  if (key === 'fast' || key === 'priority') return 'Fast';
  return key.charAt(0).toUpperCase() + key.slice(1);
}

function resolveModelOption(
  selection: ModelSelectionDTO | null | undefined,
  catalog: HarnessCatalogItemDTO[],
): HarnessModelOptionDTO | undefined {
  if (!selection || !selection.model_id) return undefined;
  const harness = catalog.find((h) => h.id === selection.harness_id);
  return harness?.models.find(
    (m) =>
      m.id === selection.model_id &&
      (!selection.provider_id || !m.provider_id || m.provider_id === selection.provider_id),
  );
}

function resolveFriendlyModelLabel(
  selection: ModelSelectionDTO | null | undefined,
  catalog: HarnessCatalogItemDTO[],
): string {
  if (!selection || !selection.model_id) return 'Select model';
  const found = resolveModelOption(selection, catalog);
  if (found?.label) return found.label;
  return selection.model_id;
}

function resolveEffortLevelsForModel(
  model: HarnessModelOptionDTO | undefined,
  harness: HarnessCatalogItemDTO | undefined,
): string[] | undefined {
  // Explicitly preserve empty array if a model explicitly declares no effort levels.
  if (model && Array.isArray(model.effort_levels)) {
    return model.effort_levels;
  }
  return harness?.effort_levels;
}

function clampEffortForLevels(variant: string, levels?: string[], defaultEffort?: string): string {
  if (levels && levels.length === 0) return '';
  const effectiveLevels = levels && levels.length >= 2 ? levels : ['low', 'medium', 'high', 'xhigh'];
  const normalized = variant.trim().toLowerCase();
  if (normalized && effectiveLevels.includes(normalized)) {
    return normalized;
  }
  if (defaultEffort && effectiveLevels.includes(defaultEffort.toLowerCase())) {
    return defaultEffort.toLowerCase();
  }
  if (effectiveLevels.includes('medium')) return 'medium';
  if (effectiveLevels.includes('high')) return 'high';
  return effectiveLevels[0] ?? 'medium';
}

function clampSpeedForModel(speedMode: string, speedModes?: HarnessSpeedModeDTO[]): string {
  const norm = speedMode.trim().toLowerCase();
  if (!norm || norm === 'standard' || norm === 'off') return '';
  if (!speedModes || speedModes.length === 0) return '';
  const match = speedModes.find((s) => s.id.toLowerCase() === norm);
  return match ? match.id : '';
}

export function ModelSwitcherPopover({
  active,
  defaultModel,
  overridden = false,
  harnessesCatalog,
  switching = false,
  disabled = false,
  onSelectModel,
  onResetModel,
  onRefreshHarnesses,
}: ModelSwitcherPopoverProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const searchInputRef = useRef<HTMLInputElement>(null);

  const orderedCatalog = useMemo(() => {
    const base = harnessesCatalog.length > 0 ? harnessesCatalog : FALLBACK_CATALOG;
    return [...base].sort((a, b) => {
      const ia = HARNESS_ORDER.indexOf(a.id);
      const ib = HARNESS_ORDER.indexOf(b.id);
      if (ia !== -1 && ib !== -1) return ia - ib;
      if (ia !== -1) return -1;
      if (ib !== -1) return 1;
      return a.label.localeCompare(b.label);
    });
  }, [harnessesCatalog]);

  const effectiveSelection: ModelSelectionDTO | null = active?.model_id
    ? active
    : defaultModel?.model_id
      ? defaultModel
      : null;

  const initialHarnessId =
    effectiveSelection?.harness_id ||
    orderedCatalog.find((h) => h.installed)?.id ||
    orderedCatalog[0]?.id ||
    'claude';
  const initialVariant = effectiveSelection?.variant || 'medium';
  const initialSpeed = effectiveSelection?.speed_mode || '';
  const initialContextWindow = effectiveSelection?.context_window_tokens ?? 0;

  const [state, dispatch] = useModelSwitcherState(
    initialHarnessId,
    initialVariant,
    initialSpeed,
    initialContextWindow,
  );
  const {
    open,
    search,
    selectedHarnessId,
    draftVariant,
    draftSpeedMode,
    draftContextWindowTokens,
    refreshing,
  } = state;

  // Close on outside click or Escape key.
  useEffect(() => {
    if (!open) return;
    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (containerRef.current && target && !containerRef.current.contains(target)) {
        dispatch({ type: 'close' });
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        dispatch({ type: 'close' });
      }
    };
    document.addEventListener('pointerdown', handlePointerDown, true);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown, true);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open, dispatch]);

  // Autofocus search input when opening.
  useEffect(() => {
    if (!open) return;
    const timer = window.setTimeout(() => searchInputRef.current?.focus(), 0);
    return () => window.clearTimeout(timer);
  }, [open]);

  const activeHarnessItem =
    orderedCatalog.find((h) => h.id === selectedHarnessId) ?? orderedCatalog[0];

  // Focus model for the footer controls: the active model when browsing its
  // harness, otherwise the first model of the browsed harness.
  const focusedModelOption = useMemo(() => {
    if (effectiveSelection?.harness_id === activeHarnessItem?.id) {
      const exact = resolveModelOption(effectiveSelection, orderedCatalog);
      if (exact) return exact;
    }
    return activeHarnessItem?.models[0];
  }, [effectiveSelection, activeHarnessItem, orderedCatalog]);

  const trimmedQuery = search.trim().toLowerCase();

  const visibleEntries = useMemo<Array<{ harness: HarnessCatalogItemDTO; model: HarnessModelOptionDTO }>>(() => {
    if (trimmedQuery) {
      const matches: Array<{ harness: HarnessCatalogItemDTO; model: HarnessModelOptionDTO }> = [];
      for (const harness of orderedCatalog) {
        const harnessHit =
          harness.label.toLowerCase().includes(trimmedQuery) ||
          harness.id.toLowerCase().includes(trimmedQuery);
        for (const model of harness.models) {
          if (
            harnessHit ||
            model.label.toLowerCase().includes(trimmedQuery) ||
            model.id.toLowerCase().includes(trimmedQuery) ||
            (model.provider_id ?? '').toLowerCase().includes(trimmedQuery)
          ) {
            matches.push({ harness, model });
          }
        }
      }
      return matches;
    }
    if (!activeHarnessItem) return [];
    return activeHarnessItem.models.map((model) => ({ harness: activeHarnessItem, model }));
  }, [orderedCatalog, activeHarnessItem, trimmedQuery]);

  const effectiveEffortLevels = resolveEffortLevelsForModel(focusedModelOption, activeHarnessItem);
  const supportsEffort = !effectiveEffortLevels || effectiveEffortLevels.length >= 2;
  const sliderValue = clampEffortForLevels(
    draftVariant,
    effectiveEffortLevels,
    focusedModelOption?.default_effort,
  );

  // Speed modes supported by the focused model (or any model in the active harness if browsing).
  const availableSpeedModes: HarnessSpeedModeDTO[] = useMemo(() => {
    if (focusedModelOption?.speed_modes && focusedModelOption.speed_modes.length > 0) {
      return focusedModelOption.speed_modes;
    }
    return [];
  }, [focusedModelOption]);

  const activeSpeedValue = clampSpeedForModel(draftSpeedMode, availableSpeedModes);
  const contextPresets = useMemo(
    () => resolveContextPresetsForModel(focusedModelOption),
    [focusedModelOption],
  );
  const activeContextWindow = clampContextWindowForModel(draftContextWindowTokens, focusedModelOption);

  const triggerLabel = resolveFriendlyModelLabel(effectiveSelection, orderedCatalog);
  const triggerEffort = formatEffortLabel(effectiveSelection?.variant);
  const triggerSpeed = formatSpeedLabel(effectiveSelection?.speed_mode);
  const triggerContext = formatContextWindowTag(effectiveSelection?.context_window_tokens);
  const defaultLabel = resolveFriendlyModelLabel(defaultModel, orderedCatalog);

  const handleChooseModel = (harness: HarnessCatalogItemDTO, model: HarnessModelOptionDTO) => {
    const modelEfforts = resolveEffortLevelsForModel(model, harness);
    const nextVariant = clampEffortForLevels(draftVariant, modelEfforts, model.default_effort);
    const nextSpeed = clampSpeedForModel(draftSpeedMode, model.speed_modes);
    const nextCtx = clampContextWindowForModel(draftContextWindowTokens, model);
    void onSelectModel({
      harness_id: harness.id,
      provider_id: model.provider_id,
      model_id: model.id,
      variant: nextVariant || undefined,
      speed_mode: nextSpeed || undefined,
      context_window_tokens: nextCtx || undefined,
    });
    dispatch({ type: 'close' });
  };

  const handleEffortChange = (nextVariant: string) => {
    dispatch({ type: 'set_draft_variant', variant: nextVariant });
    if (
      effectiveSelection &&
      effectiveSelection.model_id &&
      effectiveSelection.harness_id === selectedHarnessId &&
      (effectiveSelection.variant ?? '').toLowerCase() !== nextVariant.toLowerCase()
    ) {
      void onSelectModel({
        harness_id: effectiveSelection.harness_id,
        provider_id: effectiveSelection.provider_id,
        model_id: effectiveSelection.model_id,
        variant: nextVariant,
        speed_mode: activeSpeedValue || undefined,
        context_window_tokens: activeContextWindow || undefined,
      });
    }
  };

  const handleSpeedChange = (nextSpeedMode: string) => {
    dispatch({ type: 'set_draft_speed_mode', speedMode: nextSpeedMode });
    if (
      effectiveSelection &&
      effectiveSelection.model_id &&
      effectiveSelection.harness_id === selectedHarnessId &&
      (effectiveSelection.speed_mode ?? '').toLowerCase() !== nextSpeedMode.toLowerCase()
    ) {
      void onSelectModel({
        harness_id: effectiveSelection.harness_id,
        provider_id: effectiveSelection.provider_id,
        model_id: effectiveSelection.model_id,
        variant: supportsEffort ? sliderValue : effectiveSelection.variant,
        speed_mode: nextSpeedMode || undefined,
        context_window_tokens: activeContextWindow || undefined,
      });
    }
  };

  const handleContextWindowChange = (nextTokens: number) => {
    dispatch({ type: 'set_draft_context_window', tokens: nextTokens });
    if (
      effectiveSelection &&
      effectiveSelection.model_id &&
      effectiveSelection.harness_id === selectedHarnessId &&
      (effectiveSelection.context_window_tokens ?? 0) !== nextTokens
    ) {
      void onSelectModel({
        harness_id: effectiveSelection.harness_id,
        provider_id: effectiveSelection.provider_id,
        model_id: effectiveSelection.model_id,
        variant: supportsEffort ? sliderValue : effectiveSelection.variant,
        speed_mode: activeSpeedValue || undefined,
        context_window_tokens: nextTokens > 0 ? nextTokens : undefined,
      });
    }
  };

  const handleRefresh = async () => {
    if (!onRefreshHarnesses || refreshing) return;
    dispatch({ type: 'set_refreshing', refreshing: true });
    try {
      await onRefreshHarnesses();
    } finally {
      dispatch({ type: 'set_refreshing', refreshing: false });
    }
  };

  return (
    <div ref={containerRef} className="relative inline-flex items-center">
      <HintTooltip
        label={
          overridden
            ? `Conversation override (bot default: ${defaultLabel}) — click to switch model & hand off context`
            : 'Switch model, harness, reasoning effort, or speed mode for this chat (hands off context)'
        }
        side="top"
      >
        <button
          type="button"
          disabled={disabled || switching}
          aria-haspopup="dialog"
          aria-expanded={open}
          aria-label="Switch conversation model"
          onClick={() => {
            const openModel = resolveModelOption(effectiveSelection, orderedCatalog);
            const openHarness = orderedCatalog.find((h) => h.id === initialHarnessId);
            dispatch({
              type: 'toggle',
              harnessId: initialHarnessId,
              variant: clampEffortForLevels(
                effectiveSelection?.variant || openModel?.default_effort || 'medium',
                resolveEffortLevelsForModel(openModel, openHarness),
                openModel?.default_effort,
              ),
              speedMode: clampSpeedForModel(effectiveSelection?.speed_mode || '', openModel?.speed_modes),
              contextWindowTokens: clampContextWindowForModel(
                effectiveSelection?.context_window_tokens ?? 0,
                openModel,
              ),
            });
          }}
          className={cn(
            'inline-flex h-7 max-w-[132px] sm:max-w-[260px] items-center gap-1.5 rounded-md border px-2 text-[11.5px] font-medium transition-colors cursor-pointer select-none',
            overridden
              ? 'border-primary/45 bg-primary/10 text-foreground hover:bg-primary/15'
              : 'border-border/70 bg-secondary/50 text-foreground/90 hover:bg-accent/70 hover:text-foreground',
            (disabled || switching) && 'opacity-60 cursor-not-allowed',
          )}
        >
          {switching ? (
            <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-primary" />
          ) : (
            <HarnessGlyph
              harnessId={effectiveSelection?.harness_id ?? initialHarnessId}
              className="h-3.5 w-3.5 shrink-0"
            />
          )}
          <span className="truncate">{triggerLabel}</span>
          {triggerEffort && (
            <span className="shrink-0 text-[10.5px] text-muted-foreground">{triggerEffort}</span>
          )}
          {triggerSpeed && (
            <span
              className="inline-flex shrink-0 items-center gap-0.5 rounded bg-amber-500/15 px-1 py-0.2 text-[9.5px] font-semibold text-amber-300"
              title={`${triggerSpeed} speed mode active`}
            >
              <Zap className="h-2.5 w-2.5 fill-current" />
              <span>{triggerSpeed}</span>
            </span>
          )}
          {triggerContext && (
            <span
              className="shrink-0 rounded bg-sky-500/15 px-1 py-0.2 font-mono text-[9.5px] font-medium text-sky-300"
              title={`Context window capped at ${triggerContext}`}
            >
              {triggerContext}
            </span>
          )}
          {overridden && (
            <span
              className="h-1.5 w-1.5 shrink-0 rounded-full bg-primary"
              aria-label="Conversation override active"
            />
          )}
          <ChevronDown className={cn('h-3 w-3 shrink-0 text-muted-foreground transition-transform', open && 'rotate-180')} />
        </button>
      </HintTooltip>

      {open && (
        <div
          role="dialog"
          aria-label="Model and harness switcher"
          className="fixed inset-x-3 bottom-[max(4.5rem,env(safe-area-inset-bottom))] z-50 overflow-hidden rounded-xl border border-border bg-popover shadow-2xl sm:absolute sm:inset-x-auto sm:bottom-full sm:left-0 sm:mb-2 sm:z-30 sm:w-[372px] sm:max-w-[calc(100vw-2rem)]"
        >
          {/* Search Header */}
          <div className="flex items-center gap-1.5 border-b border-border/70 bg-panel/80 px-2.5 py-2">
            <Search className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
            <input
              ref={searchInputRef}
              type="text"
              value={search}
              onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
              placeholder="Search all models and agents..."
              aria-label="Search models and harnesses"
              className="w-full min-w-0 bg-transparent text-xs text-foreground placeholder:text-muted-foreground/70 focus:outline-none"
            />
            {search && (
              <button
                type="button"
                onClick={() => dispatch({ type: 'set_search', search: '' })}
                aria-label="Clear search"
                className="rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
              >
                <X className="h-3 w-3" />
              </button>
            )}
            {onRefreshHarnesses && (
              <HintTooltip label="Refresh available models" side="top">
                <button
                  type="button"
                  onClick={handleRefresh}
                  disabled={refreshing}
                  aria-label="Refresh model catalog"
                  className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer disabled:opacity-50"
                >
                  <RefreshCw className={cn('h-3.5 w-3.5', refreshing && 'animate-spin')} />
                </button>
              </HintTooltip>
            )}
          </div>

          {/* Two-column body: Left vertical harness rail + Right model list */}
          <div className="flex min-h-[210px] max-h-[270px]">
            {/* Vertical harness rail */}
            <div
              role="tablist"
              aria-label="Harnesses"
              aria-orientation="vertical"
              className="w-11 shrink-0 border-r border-border/70 bg-panel/50 py-1.5 flex flex-col items-center gap-1"
            >
              {orderedCatalog.map((harness) => {
                const isSelected = !trimmedQuery && harness.id === activeHarnessItem?.id;
                const isCurrentActive = effectiveSelection?.harness_id === harness.id;
                return (
                  <HintTooltip
                    key={harness.id}
                    label={`${harness.label}${harness.installed ? '' : ' (not detected)'}`}
                    side="right"
                  >
                    <button
                      type="button"
                      role="tab"
                      aria-selected={isSelected}
                      aria-label={harness.label}
                      onClick={() => {
                        const firstModel = harness.models[0];
                        dispatch({
                          type: 'select_harness',
                          harnessId: harness.id,
                          fallbackVariant: clampEffortForLevels(
                            draftVariant,
                            resolveEffortLevelsForModel(firstModel, harness),
                            firstModel?.default_effort,
                          ),
                          fallbackSpeedMode: clampSpeedForModel(draftSpeedMode, firstModel?.speed_modes),
                          fallbackContextWindowTokens: clampContextWindowForModel(
                            draftContextWindowTokens,
                            firstModel,
                          ),
                        });
                      }}
                      className={cn(
                        'relative flex h-8 w-8 items-center justify-center rounded-lg transition-colors cursor-pointer',
                        isSelected
                          ? 'bg-accent text-foreground ring-1 ring-primary/45'
                          : 'text-muted-foreground hover:bg-accent/60 hover:text-foreground',
                      )}
                    >
                      <HarnessGlyph harnessId={harness.id} className="h-4 w-4" />
                      <span
                        className={cn(
                          'absolute bottom-0.5 right-0.5 h-1.5 w-1.5 rounded-full',
                          isCurrentActive
                            ? 'bg-primary'
                            : harness.installed
                              ? 'bg-emerald-400/80'
                              : 'bg-muted-foreground/35',
                        )}
                      />
                    </button>
                  </HintTooltip>
                );
              })}
            </div>

            {/* Model list */}
            <div className="flex-1 min-w-0 overflow-y-auto p-1.5 space-y-0.5">
              {!trimmedQuery && activeHarnessItem && (
                <div className="flex items-center justify-between px-2 py-1">
                  <span className="text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
                    {activeHarnessItem.label}
                  </span>
                  <Badge
                    variant={activeHarnessItem.installed ? 'secondary' : 'outline'}
                    className="text-[9px] px-1.5 py-0"
                  >
                    {activeHarnessItem.installed ? 'Ready' : 'Not detected'}
                  </Badge>
                </div>
              )}

              {visibleEntries.length === 0 ? (
                <div className="px-3 py-8 text-center text-xs text-muted-foreground">
                  No matching models found.
                </div>
              ) : (
                visibleEntries.map(({ harness, model }) => {
                  const isActive =
                    effectiveSelection?.harness_id === harness.id &&
                    effectiveSelection?.model_id === model.id &&
                    (!model.provider_id ||
                      !effectiveSelection?.provider_id ||
                      effectiveSelection.provider_id === model.provider_id);
                  const hasFast = Boolean(model.speed_modes && model.speed_modes.length > 0);
                  return (
                    <button
                      key={`${harness.id}:${model.provider_id ?? ''}:${model.id}`}
                      type="button"
                      onClick={() => handleChooseModel(harness, model)}
                      className={cn(
                        'w-full flex items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left transition-colors cursor-pointer',
                        isActive
                          ? 'bg-accent text-foreground'
                          : 'text-foreground/90 hover:bg-accent/60',
                      )}
                    >
                      <div className="min-w-0 flex items-center gap-2">
                        {trimmedQuery && (
                          <HarnessGlyph harnessId={harness.id} className="h-3.5 w-3.5 shrink-0" />
                        )}
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate text-xs font-medium">{model.label}</span>
                            {hasFast && (
                              <Zap
                                className="h-2.5 w-2.5 shrink-0 text-amber-400/80"
                                aria-label="Supports fast mode"
                              />
                            )}
                          </div>
                          {model.label !== model.id && (
                            <div className="truncate font-mono text-[10px] text-muted-foreground">
                              {model.id}
                            </div>
                          )}
                        </div>
                      </div>
                      <div className="flex items-center gap-1.5 shrink-0">
                        {trimmedQuery && (
                          <span className="text-[9.5px] text-muted-foreground">{harness.label}</span>
                        )}
                        {isActive && <Check className="h-3.5 w-3.5 text-primary" />}
                      </div>
                    </button>
                  );
                })
              )}
            </div>
          </div>

          {/* Reasoning Effort Slider + Speed Mode Footer */}
          <div className="border-t border-border/70 bg-panel/70 px-3 py-2.5 space-y-2">
            {supportsEffort && (
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium text-muted-foreground">Reasoning effort</span>
                <EffortSlider
                  value={sliderValue}
                  levels={effectiveEffortLevels}
                  onChange={handleEffortChange}
                  className="gap-2"
                />
              </div>
            )}

            {availableSpeedModes.length > 0 && (
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1 text-[11px] font-medium text-muted-foreground">
                  <Zap className="h-3 w-3 text-amber-400" />
                  <span>Speed</span>
                </span>
                <div
                  role="radiogroup"
                  aria-label="Speed mode"
                  className="inline-flex items-center rounded-md border border-border/80 bg-background/70 p-0.5 text-[10.5px]"
                >
                  <button
                    type="button"
                    role="radio"
                    aria-checked={activeSpeedValue === ''}
                    onClick={() => handleSpeedChange('')}
                    className={cn(
                      'rounded px-2 py-0.5 font-medium transition-colors cursor-pointer',
                      activeSpeedValue === ''
                        ? 'bg-accent text-foreground'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    Standard
                  </button>
                  {availableSpeedModes.map((mode) => {
                    const checked = activeSpeedValue.toLowerCase() === mode.id.toLowerCase();
                    return (
                      <HintTooltip
                        key={mode.id}
                        label={mode.description || `${mode.label} speed mode`}
                        side="top"
                      >
                        <button
                          type="button"
                          role="radio"
                          aria-checked={checked}
                          onClick={() => handleSpeedChange(mode.id)}
                          className={cn(
                            'inline-flex items-center gap-1 rounded px-2 py-0.5 font-medium transition-colors cursor-pointer',
                            checked
                              ? 'bg-amber-500/20 text-amber-200'
                              : 'text-muted-foreground hover:text-foreground',
                          )}
                        >
                          <Zap className="h-2.5 w-2.5 fill-current" />
                          <span>{mode.label}</span>
                        </button>
                      </HintTooltip>
                    );
                  })}
                </div>
              </div>
            )}

            {contextPresets.length > 1 && (
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1 text-[11px] font-medium text-muted-foreground">
                  <Gauge className="h-3 w-3 text-sky-400" />
                  <span>Context</span>
                </span>
                <div
                  role="radiogroup"
                  aria-label="Context window"
                  className="inline-flex items-center rounded-md border border-border/80 bg-background/70 p-0.5 text-[10.5px]"
                >
                  {contextPresets.map((preset) => {
                    const checked = activeContextWindow === preset.tokens;
                    return (
                      <HintTooltip key={preset.label} label={preset.hint} side="top">
                        <button
                          type="button"
                          role="radio"
                          aria-checked={checked}
                          onClick={() => handleContextWindowChange(preset.tokens)}
                          className={cn(
                            'rounded px-2 py-0.5 font-medium transition-colors cursor-pointer',
                            checked
                              ? preset.tokens > 0
                                ? 'bg-sky-500/20 text-sky-200'
                                : 'bg-accent text-foreground'
                              : 'text-muted-foreground hover:text-foreground',
                          )}
                        >
                          {preset.label}
                        </button>
                      </HintTooltip>
                    );
                  })}
                </div>
              </div>
            )}

            {overridden && onResetModel && (
              <div className="flex items-center justify-between gap-2 border-t border-border/50 pt-2 text-[11px]">
                <span className="truncate text-muted-foreground">
                  Bot default: <span className="text-foreground/85">{defaultLabel}</span>
                </span>
                <button
                  type="button"
                  onClick={() => {
                    void onResetModel();
                    dispatch({ type: 'close' });
                  }}
                  className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/10 cursor-pointer shrink-0"
                >
                  <RotateCcw className="h-3 w-3" />
                  <span>Reset</span>
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
