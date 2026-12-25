import { useEffect, useMemo, useRef } from 'react';
import {
  Check,
  ChevronDown,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  X,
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
};

const FALLBACK_CATALOG: HarnessCatalogItemDTO[] = [
  {
    id: 'claude',
    label: 'Claude Code',
    installed: false,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'max'],
    models: [
      { id: 'claude-opus-4-6', label: 'Claude Opus 4.6' },
      { id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6' },
      { id: 'claude-haiku-4-5', label: 'Claude Haiku 4.5' },
    ],
  },
  {
    id: 'codex',
    label: 'Codex',
    installed: false,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [
      { id: 'gpt-5.4', label: 'GPT-5.4' },
      { id: 'gpt-5.3-codex', label: 'GPT-5.3 Codex' },
      { id: 'gpt-5.1-codex-mini', label: 'GPT-5.1 Codex Mini' },
    ],
  },
  {
    id: 'antigravity',
    label: 'Antigravity',
    installed: false,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high', 'xhigh'],
    models: [
      { id: 'gemini-3-pro', label: 'Gemini 3 Pro' },
      { id: 'gemini-3-flash', label: 'Gemini 3 Flash' },
    ],
  },
  {
    id: 'opencode',
    label: 'OpenCode',
    installed: false,
    supports_read_only: true,
    permission_modes: [],
    effort_levels: ['low', 'medium', 'high'],
    models: [
      { id: 'anthropic/claude-sonnet-4-5', label: 'Claude Sonnet 4.5', provider_id: 'anthropic' },
    ],
  },
];

function formatEffortLabel(variant?: string): string {
  const key = (variant ?? '').trim().toLowerCase();
  return key ? (EFFORT_LABELS[key] ?? key) : '';
}

function resolveFriendlyModelLabel(
  selection: ModelSelectionDTO | null | undefined,
  catalog: HarnessCatalogItemDTO[],
): string {
  if (!selection || !selection.model_id) return 'Select model';
  const harness = catalog.find((h) => h.id === selection.harness_id);
  const found = harness?.models.find(
    (m) =>
      m.id === selection.model_id &&
      (!selection.provider_id || !m.provider_id || m.provider_id === selection.provider_id),
  );
  if (found?.label) return found.label;
  return selection.model_id;
}

function clampEffortForHarness(variant: string, levels?: string[]): string {
  const effectiveLevels = levels && levels.length >= 2 ? levels : ['low', 'medium', 'high', 'xhigh'];
  const normalized = variant.trim().toLowerCase();
  if (normalized && effectiveLevels.includes(normalized)) {
    return normalized;
  }
  if (effectiveLevels.includes('medium')) return 'medium';
  if (effectiveLevels.includes('high')) return 'high';
  return effectiveLevels[0] ?? 'medium';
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

  const [state, dispatch] = useModelSwitcherState(initialHarnessId, initialVariant);
  const { open, search, selectedHarnessId, draftVariant, refreshing } = state;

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

  const effectiveEffortLevels = activeHarnessItem?.effort_levels;
  const sliderValue = clampEffortForHarness(draftVariant, effectiveEffortLevels);

  const triggerLabel = resolveFriendlyModelLabel(effectiveSelection, orderedCatalog);
  const triggerEffort = formatEffortLabel(effectiveSelection?.variant);
  const defaultLabel = resolveFriendlyModelLabel(defaultModel, orderedCatalog);

  const handleChooseModel = (harness: HarnessCatalogItemDTO, model: HarnessModelOptionDTO) => {
    const nextVariant = clampEffortForHarness(draftVariant, harness.effort_levels);
    void onSelectModel({
      harness_id: harness.id,
      provider_id: model.provider_id,
      model_id: model.id,
      variant: nextVariant,
    });
    dispatch({ type: 'close' });
  };

  const handleEffortChange = (nextVariant: string) => {
    dispatch({ type: 'set_draft_variant', variant: nextVariant });
    // If viewing the currently active harness and a model is active, apply immediately.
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
            : 'Switch model, harness, or reasoning effort for this chat (hands off context)'
        }
        side="top"
      >
        <button
          type="button"
          disabled={disabled || switching}
          aria-haspopup="dialog"
          aria-expanded={open}
          aria-label="Switch conversation model"
          onClick={() =>
            dispatch({
              type: 'toggle',
              harnessId: initialHarnessId,
              variant: clampEffortForHarness(
                effectiveSelection?.variant || 'medium',
                orderedCatalog.find((h) => h.id === initialHarnessId)?.effort_levels,
              ),
            })
          }
          className={cn(
            'inline-flex h-7 max-w-[235px] items-center gap-1.5 rounded-md border px-2 text-[11.5px] font-medium transition-colors cursor-pointer select-none',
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
          className="absolute bottom-full left-0 mb-2 z-30 w-[356px] max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-border bg-popover shadow-2xl"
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
                      onClick={() =>
                        dispatch({
                          type: 'select_harness',
                          harnessId: harness.id,
                          fallbackVariant: clampEffortForHarness(draftVariant, harness.effort_levels),
                        })
                      }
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
                          <div className="truncate text-xs font-medium">{model.label}</div>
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

          {/* Reasoning Effort Slider Footer */}
          <div className="border-t border-border/70 bg-panel/70 px-3 py-2.5 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] font-medium text-muted-foreground">Reasoning effort</span>
              <EffortSlider
                value={sliderValue}
                levels={effectiveEffortLevels}
                onChange={handleEffortChange}
                className="gap-2"
              />
            </div>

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
