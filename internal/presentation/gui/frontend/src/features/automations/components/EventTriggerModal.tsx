import { Loader2, ShieldAlert, Sparkles, X, Zap } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import type { CatalogEntryDTO } from '@/shared/api/types';
import type { EventActionKind, EventTriggerKind, ScheduleExecutionMode } from '../api/types';
import type { AutomationsAction, AutomationsState } from '../hooks/useAutomationsState';

interface EventTriggerModalProps {
  state: AutomationsState;
  dispatch: React.Dispatch<AutomationsAction>;
  projects: CatalogEntryDTO[];
  botOptions: Array<{ id: string; label: string }>;
  isPending: boolean;
  onSubmit: () => void;
}

export function EventTriggerModal({
  state,
  dispatch,
  projects,
  botOptions,
  isPending,
  onSubmit,
}: EventTriggerModalProps) {
  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Create event trigger"
      className="absolute inset-0 z-30 flex items-center justify-center bg-black/65 backdrop-blur-[2px] p-4"
    >
      <div className="flex max-h-[92%] w-full max-w-[940px] flex-col overflow-hidden rounded-2xl border border-border bg-card shadow-2xl">
        <div className="flex items-center justify-between border-b border-border px-5 py-3">
          <div className="flex items-center gap-2">
            <Zap className="h-4 w-4 text-amber-400" />
            <span className="text-xs font-semibold text-foreground">Create Event Trigger</span>
          </div>
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="ghost"
              onClick={() => dispatch({ type: 'apply_next_rule_template' })}
            >
              <Sparkles className="h-3.5 w-3.5 text-amber-300" />
              <span>Use template</span>
            </Button>
            <Button
              size="icon-sm"
              variant="ghost"
              onClick={() => dispatch({ type: 'set_show_create_rule', open: false })}
              aria-label="Close event trigger modal"
            >
              <X className="h-4 w-4" />
            </Button>
          </div>
        </div>

        {state.ruleError && (
          <div className="border-b border-destructive/30 bg-destructive/10 px-5 py-2 text-xs text-destructive">
            {state.ruleError}
          </div>
        )}

        <div className="grid flex-1 min-h-0 grid-cols-1 md:grid-cols-[1fr_330px] divide-y md:divide-y-0 md:divide-x divide-border overflow-hidden">
          {/* Left: Rule name + Prompt Template */}
          <div className="flex flex-col p-5 space-y-3 min-h-0 overflow-y-auto">
            <input
              value={state.ruleName}
              onChange={(e) => dispatch({ type: 'patch_form', patch: { ruleName: e.target.value } })}
              aria-label="Event trigger name"
              placeholder="Trigger rule name..."
              className="bg-transparent text-xl font-semibold tracking-tight text-foreground placeholder:text-muted-foreground/50 focus:outline-none"
            />
            <div className="text-[10.5px] font-semibold uppercase tracking-wider text-muted-foreground">
              Prompt Template
            </div>
            <textarea
              value={state.rulePromptTemplate}
              onChange={(e) =>
                dispatch({ type: 'patch_form', patch: { rulePromptTemplate: e.target.value } })
              }
              aria-label="Event prompt template"
              placeholder="Optional prompt template. Supports {{source_bot_id}}, {{branch}}, {{pr_number}}, {{ci_summary}}, {{card_title}}, {{to_column}}, {{comment_author}}, {{comment_body}}..."
              className="min-h-[150px] flex-1 resize-none rounded-lg border border-border bg-background/70 p-3 text-xs leading-relaxed text-foreground placeholder:text-muted-foreground/60 focus:border-primary focus:outline-none"
            />
            <div className="flex items-start gap-2 rounded-lg border border-border/70 bg-panel/40 px-3 py-2 text-[11px] text-muted-foreground">
              <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400" />
              <span>
                Built-in loop guards block self-triggers, enforce per-entity cooldowns, cap hourly triggers,
                and bound chain depth. Repository <code>.conduit/</code> rules always require explicit human trust.
              </span>
            </div>
          </div>

          {/* Right: Trigger, Target & Loop Guard Settings */}
          <div className="overflow-y-auto p-5 space-y-3.5 bg-panel/25">
            <div className="space-y-1">
              <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Trigger Event
              </label>
              <Select
                value={state.ruleTrigger}
                onValueChange={(v) =>
                  dispatch({ type: 'patch_form', patch: { ruleTrigger: v as EventTriggerKind } })
                }
              >
                <SelectTrigger size="md" aria-label="Trigger event">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="on_task_completed">Task Completed (bot handoff)</SelectItem>
                  <SelectItem value="on_ci_failed">CI Pipeline Failed</SelectItem>
                  <SelectItem value="on_pr_comment">PR Review Comment</SelectItem>
                  <SelectItem value="on_board_column_changed">Board Column Changed</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Project Scope
              </label>
              <Select
                value={state.ruleProjectId || '__all__'}
                onValueChange={(v) =>
                  dispatch({ type: 'patch_form', patch: { ruleProjectId: v === '__all__' ? '' : v } })
                }
              >
                <SelectTrigger size="md" aria-label="Trigger project scope">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__all__">All Projects</SelectItem>
                  {projects.map((p) => (
                    <SelectItem key={p.project.id} value={p.project.id}>
                      {p.project.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {state.ruleTrigger === 'on_task_completed' && (
              <div className="space-y-1">
                <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Source Bot Filter
                </label>
                <Select
                  value={state.ruleSourceBotId || '__any__'}
                  onValueChange={(v) =>
                    dispatch({ type: 'patch_form', patch: { ruleSourceBotId: v === '__any__' ? '' : v } })
                  }
                >
                  <SelectTrigger size="md" aria-label="Source bot filter">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="__any__">Any Bot</SelectItem>
                    {botOptions.map((b) => (
                      <SelectItem key={b.id} value={b.id}>
                        {b.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}

            {state.ruleTrigger === 'on_board_column_changed' && (
              <div className="space-y-1">
                <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Target Column
                </label>
                <Select
                  value={state.ruleTargetColumn || 'in_progress'}
                  onValueChange={(ruleTargetColumn) =>
                    dispatch({ type: 'patch_form', patch: { ruleTargetColumn } })
                  }
                >
                  <SelectTrigger size="md" aria-label="Target board column">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="backlog">Backlog</SelectItem>
                    <SelectItem value="in_progress">In Progress</SelectItem>
                    <SelectItem value="in_review">In Review</SelectItem>
                    <SelectItem value="done">Done</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            )}

            {(state.ruleTrigger === 'on_ci_failed' || state.ruleTrigger === 'on_pr_comment') && (
              <div className="space-y-1">
                <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Branch Prefix (optional)
                </label>
                <Input
                  value={state.ruleBranchPrefix}
                  onChange={(e) =>
                    dispatch({ type: 'patch_form', patch: { ruleBranchPrefix: e.target.value } })
                  }
                  placeholder="e.g. feat/ or main"
                  className="h-8 text-xs font-mono bg-background"
                />
              </div>
            )}

            <div className="space-y-1">
              <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Target Bot
              </label>
              <Select
                value={state.ruleTargetBotId || 'reviewer'}
                onValueChange={(ruleTargetBotId) =>
                  dispatch({ type: 'patch_form', patch: { ruleTargetBotId } })
                }
              >
                <SelectTrigger size="md" aria-label="Target bot">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {botOptions.map((b) => (
                    <SelectItem key={b.id} value={b.id}>
                      {b.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="grid grid-cols-2 gap-2">
              <div className="space-y-1">
                <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Action
                </label>
                <Select
                  value={state.ruleActionKind}
                  onValueChange={(v) =>
                    dispatch({ type: 'patch_form', patch: { ruleActionKind: v as EventActionKind } })
                  }
                >
                  <SelectTrigger size="sm" aria-label="Trigger action">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="run_bot_turn">Run Bot Turn</SelectItem>
                    <SelectItem value="notify_thread">Notify Thread</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <label className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                  Isolation
                </label>
                <Select
                  value={state.ruleExecutionMode}
                  onValueChange={(v) =>
                    dispatch({
                      type: 'patch_form',
                      patch: { ruleExecutionMode: v as ScheduleExecutionMode },
                    })
                  }
                >
                  <SelectTrigger size="sm" aria-label="Execution isolation">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="read_only">Read-only</SelectItem>
                    <SelectItem value="action_worktree">Isolated Worktree</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="space-y-1.5 pt-1 border-t border-border/70">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                Loop Guards
              </div>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <label className="text-[10px] text-muted-foreground">Cooldown (s)</label>
                  <Input
                    type="number"
                    min={0}
                    value={state.ruleCooldownSeconds}
                    onChange={(e) =>
                      dispatch({ type: 'patch_form', patch: { ruleCooldownSeconds: e.target.value } })
                    }
                    aria-label="Cooldown seconds"
                    className="h-7 text-xs font-mono bg-background"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-[10px] text-muted-foreground">Max / hr</label>
                  <Input
                    type="number"
                    min={1}
                    max={120}
                    value={state.ruleMaxTriggersPerHour}
                    onChange={(e) =>
                      dispatch({
                        type: 'patch_form',
                        patch: { ruleMaxTriggersPerHour: e.target.value },
                      })
                    }
                    aria-label="Max triggers per hour"
                    className="h-7 text-xs font-mono bg-background"
                  />
                </div>
                <div className="space-y-1">
                  <label className="text-[10px] text-muted-foreground">Max Chain</label>
                  <Input
                    type="number"
                    min={1}
                    max={8}
                    value={state.ruleMaxChainDepth}
                    onChange={(e) =>
                      dispatch({ type: 'patch_form', patch: { ruleMaxChainDepth: e.target.value } })
                    }
                    aria-label="Max chain depth"
                    className="h-7 text-xs font-mono bg-background"
                  />
                </div>
              </div>
            </div>
          </div>
        </div>

        <div className="flex items-center justify-between border-t border-border bg-panel/60 px-5 py-3">
          <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
            <Zap className="h-3.5 w-3.5 text-amber-400" />
            Evaluated locally with deterministic loop guards and persisted in Turso.
          </span>
          <div className="flex items-center gap-2">
            <Button
              variant="ghost"
              onClick={() => dispatch({ type: 'set_show_create_rule', open: false })}
            >
              Cancel
            </Button>
            <Button disabled={isPending} onClick={onSubmit}>
              {isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              <span>Create Event Trigger</span>
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
