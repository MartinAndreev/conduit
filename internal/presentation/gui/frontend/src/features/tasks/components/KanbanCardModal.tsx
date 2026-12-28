import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { Loader2, Trash2, X } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { SearchableSelect, type SearchableOption } from '@/shared/ui/searchable-select';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import type { BotGroupDTO, EffectiveBotProfile } from '@/shared/api/types';
import type {
  CreateKanbanCardInput,
  KanbanBoardCardDTO,
  KanbanProjectSummaryDTO,
  KanbanStatus,
  UpdateKanbanCardInput,
} from '../api/types';

export interface KanbanCardModalProps {
  open: boolean;
  mode: 'create' | 'edit';
  card?: KanbanBoardCardDTO | null;
  projects: KanbanProjectSummaryDTO[];
  bots?: EffectiveBotProfile[];
  groups?: BotGroupDTO[];
  defaultProjectId?: string;
  defaultStatus?: KanbanStatus;
  submitting?: boolean;
  deleting?: boolean;
  error?: string | null;
  onClose: () => void;
  onCreate: (input: CreateKanbanCardInput) => void | Promise<void>;
  onUpdate: (input: UpdateKanbanCardInput) => void | Promise<void>;
  onDelete?: (projectId: string, cardId: string) => void | Promise<void>;
}

export function KanbanCardModal({
  open,
  mode,
  card,
  projects,
  bots = [],
  groups = [],
  defaultProjectId,
  defaultStatus = 'backlog',
  submitting = false,
  deleting = false,
  error,
  onClose,
  onCreate,
  onUpdate,
  onDelete,
}: KanbanCardModalProps) {
  const [projectId, setProjectId] = useState(defaultProjectId || projects[0]?.id || '');
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [status, setStatus] = useState<KanbanStatus>(defaultStatus);
  const [priority, setPriority] = useState<number>(3);
  const [labelsInput, setLabelsInput] = useState('');
  const [assignee, setAssignee] = useState('');
  const [externalProvider, setExternalProvider] = useState('');
  const [externalId, setExternalId] = useState('');
  const [externalUrl, setExternalUrl] = useState('');
  const [confirmDelete, setConfirmDelete] = useState(false);

  useEffect(() => {
    if (!open) return;
    setConfirmDelete(false);
    if (mode === 'edit' && card) {
      setProjectId(card.project_id);
      setTitle(card.title);
      setDescription(card.description ?? '');
      setStatus(card.status);
      setPriority(card.priority || 3);
      setLabelsInput((card.labels ?? []).join(', '));
      setAssignee(card.assignee ?? '');
      setExternalProvider(card.external_provider ?? '');
      setExternalId(card.external_id ?? '');
      setExternalUrl(card.external_url ?? '');
    } else {
      setProjectId(
        defaultProjectId && defaultProjectId !== 'all'
          ? defaultProjectId
          : projects[0]?.id || '',
      );
      setTitle('');
      setDescription('');
      setStatus(defaultStatus);
      setPriority(3);
      setLabelsInput('');
      setAssignee('');
      setExternalProvider('');
      setExternalId('');
      setExternalUrl('');
    }
  }, [open, mode, card, defaultProjectId, defaultStatus, projects]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting && !deleting) {
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, submitting, deleting, onClose]);

  const assigneeOptions = useMemo<SearchableOption[]>(() => {
    const opts: SearchableOption[] = [
      { value: '', label: 'Unassigned', sublabel: 'No assignee' },
      { value: 'human', label: 'Me (Human)', sublabel: 'Human owner' },
    ];
    const seen = new Set<string>(['', 'human']);

    const sortedBots = [...bots].sort((a, b) => Number(b.enabled) - Number(a.enabled));
    for (const bot of sortedBots) {
      const handle = `@${bot.id}`;
      if (seen.has(handle)) continue;
      seen.add(handle);
      opts.push({
        value: handle,
        label: bot.name || bot.id,
        sublabel: `${handle}${bot.role ? ` · ${bot.role}` : ''}${!bot.enabled ? ' (disabled)' : ''}`,
      });
    }

    for (const group of groups) {
      const handle = `@${group.id}`;
      if (seen.has(handle)) continue;
      seen.add(handle);
      opts.push({
        value: handle,
        label: `${group.name || group.id} (Group)`,
        sublabel: `${handle} · ${group.members.length} bots`,
      });
    }

    const current = assignee.trim();
    if (current && !seen.has(current)) {
      opts.push({ value: current, label: current, sublabel: 'Custom assignee' });
    }
    return opts;
  }, [bots, groups, assignee]);

  if (!open) return null;

  const parsedLabels = labelsInput
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedTitle = title.trim();
    if (!trimmedTitle || !projectId) return;

    if (mode === 'edit' && card) {
      await onUpdate({
        projectId: card.project_id,
        cardId: card.id,
        title: trimmedTitle,
        description: description.trim(),
        status,
        priority,
        labels: parsedLabels,
        has_labels: true,
        assignee: assignee.trim(),
        external_provider: externalProvider.trim(),
        external_id: externalId.trim(),
        external_url: externalUrl.trim(),
        expected_version: card.version,
      });
    } else {
      await onCreate({
        projectId,
        title: trimmedTitle,
        description: description.trim() || undefined,
        status,
        priority,
        labels: parsedLabels.length > 0 ? parsedLabels : undefined,
        assignee: assignee.trim() || undefined,
        external_provider: externalProvider.trim() || undefined,
        external_id: externalId.trim() || undefined,
        external_url: externalUrl.trim() || undefined,
      });
    }
  };

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px] p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting && !deleting) {
          onClose();
        }
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={mode === 'edit' ? 'Edit Kanban card' : 'Create Kanban card'}
        className="w-full max-w-lg rounded-xl border border-border bg-panel text-foreground shadow-2xl overflow-visible"
      >
        <div className="flex items-center justify-between border-b border-border px-4 py-3">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold">
              {mode === 'edit' ? `Edit ${card?.key ?? 'Card'}` : 'New Kanban Card'}
            </h2>
          </div>
          <Button
            size="icon-sm"
            variant="ghost"
            onClick={onClose}
            disabled={submitting || deleting}
            aria-label="Close card modal"
          >
            <X className="h-4 w-4" />
          </Button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5 p-4 text-xs">
          {error && (
            <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-[11.5px] text-destructive">
              {error}
            </div>
          )}

          {mode === 'create' && (
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">Project</label>
              <Select value={projectId} onValueChange={setProjectId}>
                <SelectTrigger size="sm" aria-label="Card project">
                  <SelectValue placeholder="Select project" />
                </SelectTrigger>
                <SelectContent>
                  {projects.map((p) => (
                    <SelectItem key={p.id} value={p.id}>
                      {p.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}

          <div className="space-y-1">
            <label className="text-[11px] font-medium text-muted-foreground">Title</label>
            <Input
              autoFocus
              required
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="e.g. Implement OAuth callback PKCE verification"
              className="h-8 text-xs bg-background"
            />
          </div>

          <div className="space-y-1">
            <label className="text-[11px] font-medium text-muted-foreground">Description</label>
            <textarea
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Acceptance criteria, context, or links..."
              className="w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring resize-y"
            />
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">Status</label>
              <Select value={status} onValueChange={(v) => setStatus(v as KanbanStatus)}>
                <SelectTrigger size="sm" aria-label="Card status">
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

            <div className="space-y-1">
              <label className="text-[11px] font-medium text-muted-foreground">Priority</label>
              <Select value={String(priority)} onValueChange={(v) => setPriority(Number(v))}>
                <SelectTrigger size="sm" aria-label="Card priority">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="1">P1 — Urgent</SelectItem>
                  <SelectItem value="2">P2 — High</SelectItem>
                  <SelectItem value="3">P3 — Medium</SelectItem>
                  <SelectItem value="4">P4 — Low</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1">
              <label className="block text-[11px] font-medium text-muted-foreground">
                Labels (comma-separated)
              </label>
              <Input
                value={labelsInput}
                onChange={(e) => setLabelsInput(e.target.value)}
                placeholder="frontend, auth, p0"
                className="h-8 text-xs bg-background"
              />
            </div>

            <div className="space-y-1">
              <label className="block text-[11px] font-medium text-muted-foreground">Assignee</label>
              <SearchableSelect
                value={assignee}
                onValueChange={setAssignee}
                options={assigneeOptions}
                placeholder="Assign bot, group, or human..."
                searchPlaceholder="Search bots or groups..."
                emptyLabel="No matching bots or assignees"
                countNoun="assignees"
                ariaLabel="Card assignee"
                triggerClassName="h-8 bg-background"
                searchableThreshold={4}
              />
            </div>
          </div>

          <details className="rounded-lg border border-border/70 bg-background/40 px-3 py-2">
            <summary className="cursor-pointer text-[11px] font-medium text-muted-foreground select-none">
              External Story Link (optional — Linear / Jira / GitHub)
            </summary>
            <div className="mt-2.5 grid grid-cols-2 gap-2">
              <Input
                value={externalProvider}
                onChange={(e) => setExternalProvider(e.target.value)}
                placeholder="Provider (linear, jira, github)"
                className="h-7 text-[11.5px] bg-background"
              />
              <Input
                value={externalId}
                onChange={(e) => setExternalId(e.target.value)}
                placeholder="External Key / ID (e.g. CON-16)"
                className="h-7 text-[11.5px] bg-background"
              />
              <Input
                value={externalUrl}
                onChange={(e) => setExternalUrl(e.target.value)}
                placeholder="https://linear.app/..."
                className="col-span-2 h-7 text-[11.5px] bg-background"
              />
            </div>
          </details>

          <div className="flex items-center justify-between gap-2 border-t border-border/70 pt-3">
            <div>
              {mode === 'edit' && card && onDelete && !card.read_only && (
                confirmDelete ? (
                  <div className="inline-flex items-center gap-1.5">
                    <Button
                      type="button"
                      size="sm"
                      variant="destructive"
                      disabled={deleting}
                      onClick={() => void onDelete(card.project_id, card.id)}
                    >
                      {deleting ? <Loader2 className="h-3 w-3 animate-spin" /> : <Trash2 className="h-3 w-3" />}
                      <span>Confirm Delete</span>
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      disabled={deleting}
                      onClick={() => setConfirmDelete(false)}
                    >
                      Cancel
                    </Button>
                  </div>
                ) : (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="text-muted-foreground hover:text-destructive"
                    onClick={() => setConfirmDelete(true)}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    <span>Delete</span>
                  </Button>
                )
              )}
            </div>

            <div className="flex items-center gap-2">
              <Button type="button" size="sm" variant="ghost" onClick={onClose} disabled={submitting}>
                Cancel
              </Button>
              <Button
                type="submit"
                size="sm"
                disabled={submitting || !title.trim() || !projectId}
              >
                {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                <span>{mode === 'edit' ? 'Save Changes' : 'Create Card'}</span>
              </Button>
            </div>
          </div>
        </form>
      </div>
    </div>,
    document.body,
  );
}
