import { useEffect, useMemo, useReducer, useRef } from 'react';
import { createPortal } from 'react-dom';
import {
  Check,
  FolderGit2,
  GitBranch,
  Link2,
  Loader2,
  Plus,
  Settings,
  Terminal,
  Trash2,
  Users,
  X,
} from 'lucide-react';
import { Avatar } from '@/shared/ui/primitives';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { cn } from '@/shared/lib/utils';
import {
  isBotEnabledForProject,
  type CatalogEntryDTO,
  type EffectiveBotProfile,
  type ProjectPMMappingDTO,
  type ProjectSettingsDTO,
} from '@/shared/api/types';

export interface SaveProjectSettingsInput {
  projectId: string;
  displayName: string;
  defaultBaseBranch: string;
  setupCommand: string;
  pmMappings: ProjectPMMappingDTO[];
  selectedBotIds: string[];
}

export interface ProjectSettingsModalProps {
  open: boolean;
  entry: CatalogEntryDTO | null;
  bots: EffectiveBotProfile[];
  onClose: () => void;
  onLoadSettings: (projectId: string) => Promise<ProjectSettingsDTO>;
  onSave: (input: SaveProjectSettingsInput) => Promise<void> | void;
}

interface ModalState {
  loading: boolean;
  saving: boolean;
  error: string | null;
  displayName: string;
  defaultBaseBranch: string;
  setupCommand: string;
  pmMappings: ProjectPMMappingDTO[];
  selectedBotIds: string[];
}

type ModalAction =
  | { type: 'start_load'; displayName: string; selectedBotIds: string[] }
  | { type: 'loaded'; settings: ProjectSettingsDTO; fallbackName: string }
  | { type: 'load_error'; error: string }
  | { type: 'set_field'; field: 'displayName' | 'defaultBaseBranch' | 'setupCommand'; value: string }
  | { type: 'toggle_bot'; botId: string }
  | { type: 'add_mapping' }
  | { type: 'update_mapping'; index: number; patch: Partial<ProjectPMMappingDTO> }
  | { type: 'remove_mapping'; index: number }
  | { type: 'set_saving'; saving: boolean }
  | { type: 'set_error'; error: string | null };

function reducer(state: ModalState, action: ModalAction): ModalState {
  switch (action.type) {
    case 'start_load':
      return {
        loading: true,
        saving: false,
        error: null,
        displayName: action.displayName,
        defaultBaseBranch: '',
        setupCommand: '',
        pmMappings: [],
        selectedBotIds: action.selectedBotIds,
      };
    case 'loaded':
      return {
        ...state,
        loading: false,
        displayName: action.settings.display_name || action.fallbackName,
        defaultBaseBranch: action.settings.default_base_branch || '',
        setupCommand: action.settings.setup_command || '',
        pmMappings: action.settings.pm_mappings ? action.settings.pm_mappings.map((m) => ({ ...m })) : [],
      };
    case 'load_error':
      return { ...state, loading: false, error: action.error };
    case 'set_field':
      return { ...state, [action.field]: action.value };
    case 'toggle_bot': {
      const exists = state.selectedBotIds.includes(action.botId);
      return {
        ...state,
        selectedBotIds: exists
          ? state.selectedBotIds.filter((id) => id !== action.botId)
          : [...state.selectedBotIds, action.botId],
      };
    }
    case 'add_mapping':
      return {
        ...state,
        pmMappings: [...state.pmMappings, { provider: 'linear', team: '', project_key: '' }],
      };
    case 'update_mapping':
      return {
        ...state,
        pmMappings: state.pmMappings.map((m, idx) =>
          idx === action.index ? { ...m, ...action.patch } : m,
        ),
      };
    case 'remove_mapping':
      return {
        ...state,
        pmMappings: state.pmMappings.filter((_, idx) => idx !== action.index),
      };
    case 'set_saving':
      return { ...state, saving: action.saving };
    case 'set_error':
      return { ...state, error: action.error };
    default:
      return state;
  }
}

const INITIAL_STATE: ModalState = {
  loading: false,
  saving: false,
  error: null,
  displayName: '',
  defaultBaseBranch: '',
  setupCommand: '',
  pmMappings: [],
  selectedBotIds: [],
};

const PM_PROVIDERS: ReadonlyArray<{ id: string; label: string; teamPlaceholder: string; projPlaceholder: string }> = [
  { id: 'linear', label: 'Linear', teamPlaceholder: 'Team keys (e.g. CON, OPS)', projPlaceholder: 'Project names (optional, CSV)' },
  { id: 'jira', label: 'Jira', teamPlaceholder: 'Project keys (e.g. DEVEURO, KOM)', projPlaceholder: 'Boards / Projects (optional, CSV)' },
  { id: 'clickup', label: 'ClickUp', teamPlaceholder: 'Teams / Spaces (comma-separated)', projPlaceholder: 'Lists / Folders (optional, CSV)' },
];

export function ProjectSettingsModal({
  open,
  entry,
  bots,
  onClose,
  onLoadSettings,
  onSave,
}: ProjectSettingsModalProps) {
  const enabledBots = useMemo(() => bots.filter((b) => b.enabled), [bots]);
  const [state, dispatch] = useReducer(reducer, INITIAL_STATE);
  const formRef = useRef<HTMLFormElement | null>(null);

  const projectId = entry?.project.id ?? '';
  const projectName = entry?.project.name ?? '';
  const projectPath = entry?.project.canonical_path ?? '';

  useEffect(() => {
    if (!open || !projectId) return;
    let cancelled = false;
    const initialBotIds = enabledBots
      .filter((b) => isBotEnabledForProject(b, projectId))
      .map((b) => b.id);
    dispatch({ type: 'start_load', displayName: projectName, selectedBotIds: initialBotIds });
    onLoadSettings(projectId)
      .then((settings) => {
        if (!cancelled) {
          dispatch({ type: 'loaded', settings, fallbackName: projectName });
        }
      })
      .catch((err) => {
        if (!cancelled) {
          dispatch({
            type: 'load_error',
            error: err instanceof Error ? err.message : 'Failed to load project settings',
          });
        }
      });
    return () => {
      cancelled = true;
    };
  }, [open, projectId, projectName, enabledBots, onLoadSettings]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !state.saving) {
        e.preventDefault();
        onClose();
      } else if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !state.saving) {
        e.preventDefault();
        formRef.current?.requestSubmit();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, state.saving, onClose]);

  if (!open || !entry) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (state.saving) return;
    dispatch({ type: 'set_saving', saving: true });
    dispatch({ type: 'set_error', error: null });
    try {
      const cleanedMappings = state.pmMappings
        .map((m) => ({
          provider: m.provider.trim().toLowerCase(),
          team: m.team?.trim() || undefined,
          project_key: m.project_key?.trim() || undefined,
        }))
        .filter((m) => m.provider && (m.team || m.project_key));

      await Promise.resolve(
        onSave({
          projectId,
          displayName: state.displayName.trim(),
          defaultBaseBranch: state.defaultBaseBranch.trim(),
          setupCommand: state.setupCommand.trim(),
          pmMappings: cleanedMappings,
          selectedBotIds: state.selectedBotIds,
        }),
      );
      onClose();
    } catch (err) {
      dispatch({
        type: 'set_error',
        error: err instanceof Error ? err.message : String(err),
      });
    } finally {
      dispatch({ type: 'set_saving', saving: false });
    }
  };

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/65 backdrop-blur-[2px] p-4"
      role="dialog"
      aria-modal="true"
      aria-label={`Project settings for ${projectName}`}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !state.saving) onClose();
      }}
    >
      <form
        ref={formRef}
        onSubmit={(e) => void handleSubmit(e)}
        className="w-full max-w-[580px] max-h-[88vh] flex flex-col rounded-xl border border-border bg-panel shadow-2xl overflow-hidden"
      >
        {/* Header */}
        <div className="flex items-center justify-between border-b border-border/70 px-4 py-3 bg-rail/40 shrink-0">
          <div className="flex items-center gap-2 min-w-0">
            <span className="flex h-6 w-6 items-center justify-center rounded-md bg-violet-500/15 text-violet-300 shrink-0">
              <Settings className="h-3.5 w-3.5" />
            </span>
            <div className="min-w-0">
              <h2 className="text-xs font-semibold text-foreground truncate">
                Project Settings · {projectName}
              </h2>
              <p className="font-mono text-[10px] text-muted-foreground truncate" title={projectPath}>
                {projectPath}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            disabled={state.saving}
            aria-label="Close project settings"
            className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto px-4 py-4 space-y-5">
          {state.loading ? (
            <div className="flex items-center justify-center gap-2 py-8 text-xs text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              <span>Loading project settings...</span>
            </div>
          ) : (
            <>
              {/* General & Git Defaults */}
              <section className="space-y-3">
                <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                  <FolderGit2 className="h-3.5 w-3.5 text-violet-400" />
                  <span>General & Git</span>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div className="space-y-1">
                    <label htmlFor="proj-display-name" className="text-[11px] font-medium text-foreground/90">
                      Display Name
                    </label>
                    <Input
                      id="proj-display-name"
                      value={state.displayName}
                      onChange={(e) =>
                        dispatch({ type: 'set_field', field: 'displayName', value: e.target.value })
                      }
                      placeholder={projectName}
                      className="h-8 text-xs bg-background/80"
                    />
                  </div>
                  <div className="space-y-1">
                    <label
                      htmlFor="proj-base-branch"
                      className="flex items-center gap-1 text-[11px] font-medium text-foreground/90"
                    >
                      <GitBranch className="h-3 w-3 text-muted-foreground" />
                      <span>Default Base Branch</span>
                    </label>
                    <Input
                      id="proj-base-branch"
                      value={state.defaultBaseBranch}
                      onChange={(e) =>
                        dispatch({ type: 'set_field', field: 'defaultBaseBranch', value: e.target.value })
                      }
                      placeholder="main (auto-detected if empty)"
                      className="h-8 text-xs font-mono bg-background/80"
                    />
                  </div>
                </div>
                <div className="space-y-1">
                  <label
                    htmlFor="proj-setup-cmd"
                    className="flex items-center gap-1 text-[11px] font-medium text-foreground/90"
                  >
                    <Terminal className="h-3 w-3 text-muted-foreground" />
                    <span>Worktree Setup Command (optional)</span>
                  </label>
                  <Input
                    id="proj-setup-cmd"
                    value={state.setupCommand}
                    onChange={(e) =>
                      dispatch({ type: 'set_field', field: 'setupCommand', value: e.target.value })
                    }
                    placeholder="e.g. pnpm install"
                    className="h-8 text-xs font-mono bg-background/80"
                  />
                </div>
              </section>

              {/* PM Provider Mappings */}
              <section className="space-y-2.5 border-t border-border/60 pt-4">
                <div className="flex items-center justify-between">
                  <div className="space-y-0.5">
                    <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                      <Link2 className="h-3.5 w-3.5 text-sky-400" />
                      <span>Tasks & Issue Tracker Mapping</span>
                    </div>
                    <p className="text-[11px] text-muted-foreground">
                      Map Linear teams/projects or Jira project keys so external tasks belong to this project.
                    </p>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    className="h-7 px-2 text-[11px] gap-1 shrink-0"
                    onClick={() => dispatch({ type: 'add_mapping' })}
                  >
                    <Plus className="h-3 w-3" />
                    <span>Add mapping</span>
                  </Button>
                </div>

                {state.pmMappings.length === 0 ? (
                  <div className="rounded-lg border border-dashed border-border/70 bg-background/40 px-3 py-3 text-[11px] text-muted-foreground">
                    No Linear/Jira/ClickUp mappings yet. Add one (e.g. Linear team <code className="font-mono text-foreground">CON</code> or Jira project <code className="font-mono text-foreground">KOM</code>).
                  </div>
                ) : (
                  <div className="space-y-2">
                    {state.pmMappings.map((mapping, idx) => {
                      const meta =
                        PM_PROVIDERS.find((p) => p.id === mapping.provider) ?? PM_PROVIDERS[0];
                      return (
                        <div
                          key={`${idx}-${mapping.provider}`}
                          className="grid grid-cols-[118px_1fr_1fr_auto] items-center gap-2 rounded-lg border border-border/70 bg-background/50 p-2"
                        >
                          <Select
                            value={mapping.provider}
                            onValueChange={(provider) =>
                              dispatch({ type: 'update_mapping', index: idx, patch: { provider } })
                            }
                          >
                            <SelectTrigger size="sm" aria-label={`Mapping provider ${idx + 1}`}>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              {PM_PROVIDERS.map((p) => (
                                <SelectItem key={p.id} value={p.id}>
                                  {p.label}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <Input
                            value={mapping.team ?? ''}
                            onChange={(e) =>
                              dispatch({
                                type: 'update_mapping',
                                index: idx,
                                patch: { team: e.target.value },
                              })
                            }
                            placeholder={meta.teamPlaceholder}
                            aria-label={`Mapping team ${idx + 1}`}
                            className="h-8 text-xs font-mono bg-background/80"
                          />
                          <Input
                            value={mapping.project_key ?? ''}
                            onChange={(e) =>
                              dispatch({
                                type: 'update_mapping',
                                index: idx,
                                patch: { project_key: e.target.value },
                              })
                            }
                            placeholder={meta.projPlaceholder}
                            aria-label={`Mapping project ${idx + 1}`}
                            className="h-8 text-xs bg-background/80"
                          />
                          <button
                            type="button"
                            onClick={() => dispatch({ type: 'remove_mapping', index: idx })}
                            aria-label={`Remove mapping ${idx + 1}`}
                            className="rounded p-1.5 text-muted-foreground hover:bg-destructive/15 hover:text-destructive cursor-pointer"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>

              {/* Participating Bots */}
              <section className="space-y-2.5 border-t border-border/60 pt-4">
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                    <Users className="h-3.5 w-3.5 text-emerald-400" />
                    <span>Participating Bots</span>
                  </div>
                  <span className="text-[10.5px] font-mono text-muted-foreground">
                    {state.selectedBotIds.length}/{enabledBots.length} enabled
                  </span>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                  {enabledBots.map((bot) => {
                    const checked = state.selectedBotIds.includes(bot.id);
                    return (
                      <button
                        key={bot.id}
                        type="button"
                        onClick={() => dispatch({ type: 'toggle_bot', botId: bot.id })}
                        className={cn(
                          'flex items-center gap-2 rounded-lg border px-2.5 py-2 text-left transition-colors cursor-pointer',
                          checked
                            ? 'border-primary/50 bg-primary/10 text-foreground'
                            : 'border-border/60 bg-background/40 text-muted-foreground hover:border-border hover:text-foreground',
                        )}
                      >
                        <Avatar
                          label={bot.name}
                          size="sm"
                          className={checked ? 'bg-violet-500/25 text-violet-200' : 'bg-muted text-muted-foreground'}
                        />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-xs font-medium">{bot.name}</div>
                          <div className="truncate text-[10px] text-muted-foreground">
                            @{bot.id}{bot.role ? ` · ${bot.role}` : ''}
                          </div>
                        </div>
                        <span
                          className={cn(
                            'flex h-4 w-4 items-center justify-center rounded border shrink-0',
                            checked
                              ? 'border-primary bg-primary text-primary-foreground'
                              : 'border-border/80 bg-background',
                          )}
                        >
                          {checked && <Check className="h-2.5 w-2.5" />}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </section>

              {state.error && (
                <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                  {state.error}
                </div>
              )}
            </>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-end gap-2 border-t border-border/70 bg-rail/30 px-4 py-2.5 shrink-0">
          <Button type="button" size="sm" variant="ghost" onClick={onClose} disabled={state.saving}>
            Cancel
          </Button>
          <Button type="submit" size="sm" disabled={state.loading || state.saving}>
            {state.saving && <Loader2 className="h-3.5 w-3.5 animate-spin mr-1" />}
            <span>Save Settings</span>
          </Button>
        </div>
      </form>
    </div>,
    document.body,
  );
}
