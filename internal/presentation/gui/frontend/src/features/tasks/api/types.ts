import type { ExternalTaskItem, TaskStatusKind, ThreadDTO } from '@/shared/api/types';

export type KanbanStatus = TaskStatusKind;

export interface KanbanLinkedThreadSummaryDTO {
  id: string;
  title: string;
  slug: string;
  status: string;
  base_branch?: string;
}

export interface KanbanLinkedPRSummaryDTO {
  external_id?: string;
  number?: number;
  title: string;
  state: string;
  ci_status?: string;
  url?: string;
  draft?: boolean;
}

export interface KanbanTodoProgressDTO {
  total: number;
  done: number;
  in_progress: number;
  blocked: number;
}

export interface KanbanBoardCardDTO {
  id: string;
  project_id: string;
  project_name: string;
  source: string;
  key: string;
  title: string;
  description?: string;
  status: KanbanStatus;
  status_label?: string;
  priority: number;
  position: number;
  labels?: string[];
  assignee?: string;
  external_provider?: string;
  external_id?: string;
  external_url?: string;
  linked_thread?: KanbanLinkedThreadSummaryDTO;
  pr?: KanbanLinkedPRSummaryDTO;
  todo_progress?: KanbanTodoProgressDTO;
  handover_count?: number;
  latest_handover_summary?: string;
  read_only?: boolean;
  version?: number;
  created_at: string;
  updated_at: string;
}

export interface KanbanColumnSpecDTO {
  id: KanbanStatus;
  title: string;
}

export interface KanbanProjectSummaryDTO {
  id: string;
  name: string;
  card_count: number;
}

export interface KanbanProviderStatusDTO {
  plugin_id: string;
  provider: string;
  healthy: boolean;
  count: number;
  error?: string;
}

export interface KanbanBoardViewDTO {
  scope: 'global' | 'project';
  project_id?: string;
  columns: KanbanColumnSpecDTO[];
  projects: KanbanProjectSummaryDTO[];
  cards: KanbanBoardCardDTO[];
  providers?: KanbanProviderStatusDTO[];
}

export interface KanbanCardDTO {
  id: string;
  project_id: string;
  key: string;
  title: string;
  description?: string;
  status: KanbanStatus;
  priority: number;
  position: number;
  labels?: string[];
  assignee?: string;
  linked_thread_id?: string;
  external_provider?: string;
  external_id?: string;
  external_url?: string;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface CreateKanbanCardInput {
  projectId: string;
  key?: string;
  title: string;
  description?: string;
  status?: KanbanStatus;
  priority?: number;
  labels?: string[];
  assignee?: string;
  external_provider?: string;
  external_id?: string;
  external_url?: string;
}

export interface UpdateKanbanCardInput {
  projectId: string;
  cardId: string;
  title?: string;
  description?: string;
  status?: KanbanStatus;
  priority?: number;
  position?: number;
  labels?: string[];
  has_labels?: boolean;
  assignee?: string;
  external_provider?: string;
  external_id?: string;
  external_url?: string;
  expected_version?: number;
}

export interface MoveKanbanCardInput {
  projectId: string;
  cardId: string;
  status: KanbanStatus;
  position?: number;
  expected_version?: number;
}

export interface OpenKanbanCardThreadInput {
  projectId: string;
  cardId: string;
  title?: string;
  external_provider?: string;
  external_id?: string;
}

export interface OpenKanbanCardThreadResponse {
  thread: ThreadDTO;
  created: boolean;
}

/**
 * Adapts a static/mock ExternalTaskItem (used in Storybook & shell tests when
 * no daemon transport is mounted) into a KanbanBoardCardDTO so unified and
 * grouped swimlane rendering share one canonical data shape.
 */
export function externalTaskToBoardCard(item: ExternalTaskItem, index: number): KanbanBoardCardDTO {
  return {
    id: item.id,
    project_id: item.team.toLowerCase().replace(/[^a-z0-9]+/g, '-') || 'default',
    project_name: item.team || 'Workspace',
    source: item.provider,
    key: item.key,
    title: item.title,
    status: item.status,
    status_label: item.statusLabel,
    priority: item.priority,
    position: (index + 1) * 100,
    labels: item.labels,
    assignee: item.assignee.name,
    external_provider: item.provider === 'local' ? undefined : item.provider,
    external_url: item.url,
    linked_thread: item.linkedThreadId
      ? {
          id: item.linkedThreadId,
          title: item.title,
          slug: item.key.toLowerCase(),
          status: 'active',
          base_branch: item.linkedBranch,
        }
      : undefined,
    created_at: item.updatedLabel,
    updated_at: item.updatedLabel,
  };
}
