import { useCallback, useMemo, useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type {
  AuditSuggestionDTO,
  MemoryPreviewResultDTO,
  ProjectMemoryItemDTO,
  ProposalQueueItemDTO,
} from '@/shared/api/types';
import { createMemoryQueries } from '../api/queries';
import { createMemoryCommands } from '../api/commands';

export type MemoryInspectorTab = 'records' | 'proposals' | 'audit' | 'preview';
export type MemoryCategory = 'decision' | 'convention' | 'constraint' | 'fact' | 'gotcha';

export interface ProjectMemoryUIState {
  activeTab: MemoryInspectorTab;
  searchQuery: string;
  categoryFilter: 'all' | MemoryCategory;
  createOpen: boolean;
  newCategory: MemoryCategory;
  newContent: string;
  newSourcePath: string;
  selectedMergeIds: string[];
  mergeOpen: boolean;
  mergeCategory: MemoryCategory;
  mergeContent: string;
  previewQuery: string;
  previewResult: MemoryPreviewResultDTO | null;
  confirmDeleteId: string | null;
  statusMessage: string | null;
}

export type ProjectMemoryUIAction =
  | { type: 'set_tab'; tab: MemoryInspectorTab }
  | { type: 'set_search'; query: string }
  | { type: 'set_category_filter'; category: 'all' | MemoryCategory }
  | { type: 'toggle_create'; open?: boolean }
  | { type: 'set_new_category'; category: MemoryCategory }
  | { type: 'set_new_content'; content: string }
  | { type: 'set_new_source_path'; path: string }
  | { type: 'reset_create' }
  | { type: 'toggle_merge_select'; recordId: string }
  | { type: 'open_merge_modal'; initialContent: string; initialCategory: MemoryCategory }
  | { type: 'close_merge_modal' }
  | { type: 'set_merge_category'; category: MemoryCategory }
  | { type: 'set_merge_content'; content: string }
  | { type: 'set_preview_query'; query: string }
  | { type: 'set_preview_result'; result: MemoryPreviewResultDTO | null }
  | { type: 'set_confirm_delete'; recordId: string | null }
  | { type: 'set_status'; message: string | null };

export const initialProjectMemoryUIState: ProjectMemoryUIState = {
  activeTab: 'records',
  searchQuery: '',
  categoryFilter: 'all',
  createOpen: false,
  newCategory: 'decision',
  newContent: '',
  newSourcePath: '',
  selectedMergeIds: [],
  mergeOpen: false,
  mergeCategory: 'decision',
  mergeContent: '',
  previewQuery: '',
  previewResult: null,
  confirmDeleteId: null,
  statusMessage: null,
};

export function projectMemoryReducer(
  state: ProjectMemoryUIState,
  action: ProjectMemoryUIAction,
): ProjectMemoryUIState {
  switch (action.type) {
    case 'set_tab':
      return { ...state, activeTab: action.tab, statusMessage: null };
    case 'set_search':
      return { ...state, searchQuery: action.query };
    case 'set_category_filter':
      return { ...state, categoryFilter: action.category };
    case 'toggle_create':
      return {
        ...state,
        createOpen: action.open !== undefined ? action.open : !state.createOpen,
        statusMessage: null,
      };
    case 'set_new_category':
      return { ...state, newCategory: action.category };
    case 'set_new_content':
      return { ...state, newContent: action.content };
    case 'set_new_source_path':
      return { ...state, newSourcePath: action.path };
    case 'reset_create':
      return {
        ...state,
        createOpen: false,
        newContent: '',
        newSourcePath: '',
        statusMessage: 'Memory record created',
      };
    case 'toggle_merge_select': {
      const exists = state.selectedMergeIds.includes(action.recordId);
      return {
        ...state,
        selectedMergeIds: exists
          ? state.selectedMergeIds.filter((id) => id !== action.recordId)
          : [...state.selectedMergeIds, action.recordId],
      };
    }
    case 'open_merge_modal':
      return {
        ...state,
        mergeOpen: true,
        mergeContent: action.initialContent,
        mergeCategory: action.initialCategory,
      };
    case 'close_merge_modal':
      return { ...state, mergeOpen: false, selectedMergeIds: [], mergeContent: '' };
    case 'set_merge_category':
      return { ...state, mergeCategory: action.category };
    case 'set_merge_content':
      return { ...state, mergeContent: action.content };
    case 'set_preview_query':
      return { ...state, previewQuery: action.query };
    case 'set_preview_result':
      return { ...state, previewResult: action.result };
    case 'set_confirm_delete':
      return { ...state, confirmDeleteId: action.recordId };
    case 'set_status':
      return { ...state, statusMessage: action.message };
    default:
      return state;
  }
}

export interface UseProjectMemoryOptions {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  worktreeId?: string;
  fallbackRecords?: ProjectMemoryItemDTO[];
  fallbackProposals?: ProposalQueueItemDTO[];
  fallbackSuggestions?: AuditSuggestionDTO[];
}

export function useProjectMemory({
  transport,
  projectId,
  threadId,
  worktreeId,
  fallbackRecords = [],
  fallbackProposals = [],
  fallbackSuggestions = [],
}: UseProjectMemoryOptions) {
  const [state, dispatch] = useReducer(projectMemoryReducer, initialProjectMemoryUIState);
  const queryClient = useQueryClient();

  const api = useMemo(
    () =>
      transport
        ? { queries: createMemoryQueries(transport), commands: createMemoryCommands(transport) }
        : null,
    [transport],
  );

  const recordsQuery = useQuery({
    queryKey: daemonKeys.memoryRecords(projectId ?? '', state.searchQuery),
    enabled: Boolean(api && projectId),
    queryFn: () => api!.queries.listMemory(projectId!, state.searchQuery, 100),
  });

  const proposalsQuery = useQuery({
    queryKey: daemonKeys.memoryProposals(projectId ?? ''),
    enabled: Boolean(api && projectId),
    queryFn: () => api!.queries.listProposals(projectId!, 50),
  });

  const suggestionsQuery = useQuery({
    queryKey: daemonKeys.memorySuggestions(projectId ?? ''),
    enabled: Boolean(api && projectId),
    queryFn: () => api!.queries.listSuggestions(projectId!, 50),
  });

  const invalidateAll = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-records'] });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-proposals'] });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'memory-suggestions'] });
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
  }, [queryClient]);

  const createMutation = useMutation({
    mutationFn: async () => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      const srcPath = state.newSourcePath.trim();
      const sources = srcPath ? [{ kind: 'file', path: srcPath }] : undefined;
      return api.commands.createRecord(projectId, {
        category: state.newCategory,
        content: state.newContent.trim(),
        sources,
      });
    },
    onSuccess: () => {
      dispatch({ type: 'reset_create' });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Create failed' }),
  });

  const approveMutation = useMutation({
    mutationFn: async (item: ProposalQueueItemDTO) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.approveProposal(projectId, item.record_id, {
        expected_version: item.version,
        version_id: item.version_id,
        content_hash: item.content_hash,
      });
    },
    onSuccess: () => {
      dispatch({ type: 'set_status', message: 'Proposal approved into active project memory' });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Approve failed' }),
  });

  const rejectMutation = useMutation({
    mutationFn: async ({ item, reason }: { item: ProposalQueueItemDTO; reason?: string }) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.rejectProposal(projectId, item.record_id, {
        expected_version: item.version,
        reason,
      });
    },
    onSuccess: () => {
      dispatch({ type: 'set_status', message: 'Proposal rejected' });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Reject failed' }),
  });

  const mergeMutation = useMutation({
    mutationFn: async (selectedItems: ProposalQueueItemDTO[]) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.mergeProposals(projectId, {
        proposals: selectedItems.map((it) => ({ record_id: it.record_id, expected_version: it.version })),
        category: state.mergeCategory,
        content: state.mergeContent.trim(),
      });
    },
    onSuccess: () => {
      dispatch({ type: 'close_merge_modal' });
      dispatch({ type: 'set_status', message: 'Merged proposals into one active record' });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Merge failed' }),
  });

  const archiveMutation = useMutation({
    mutationFn: async (rec: ProjectMemoryItemDTO) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.archiveRecord(projectId, rec.id, { expected_version: rec.version });
    },
    onSuccess: () => {
      dispatch({ type: 'set_status', message: 'Record archived' });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Archive failed' }),
  });

  const deleteMutation = useMutation({
    mutationFn: async (rec: ProjectMemoryItemDTO) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.deleteRecord(projectId, rec.id, rec.version);
    },
    onSuccess: (res) => {
      dispatch({ type: 'set_confirm_delete', recordId: null });
      dispatch({
        type: 'set_status',
        message: `Record deleted (tombstoned, ${res.receipts_count} deletion receipt${res.receipts_count === 1 ? '' : 's'})`,
      });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Delete failed' }),
  });

  const confirmSuggestionMutation = useMutation({
    mutationFn: async (sug: AuditSuggestionDTO) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.confirmSuggestion(projectId, sug.review_id, {
        expected_version: sug.record_version,
        reason: `Confirmed agent ${sug.action} suggestion`,
      });
    },
    onSuccess: (res) => {
      dispatch({ type: 'set_status', message: `Confirmed audit ${res.action} suggestion` });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Confirm failed' }),
  });

  const dismissSuggestionMutation = useMutation({
    mutationFn: async (sug: AuditSuggestionDTO) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.dismissSuggestion(projectId, sug.review_id, {
        expected_version: sug.record_version,
        reason: 'Dismissed in Project Memory Inspector',
      });
    },
    onSuccess: () => {
      dispatch({ type: 'set_status', message: 'Audit suggestion dismissed' });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Dismiss failed' }),
  });

  const previewMutation = useMutation({
    mutationFn: async (queryText: string) => {
      if (!api || !projectId) {
        return {
          kind: 'composed',
          tokens: 180,
          memory_budget: 40000,
          search_status: 'ok',
          rendered_text: fallbackRecords
            .map((r) => `- [${r.category}] ${r.content}`)
            .join('\n'),
          items: fallbackRecords.map((r) => ({
            record_id: r.id,
            version_id: r.version_id || 'ver_1',
            mandatory: false,
            trust: r.trust,
            mode: 'full',
            tokens: 60,
          })),
          exclusions: [],
        } satisfies MemoryPreviewResultDTO;
      }
      return api.queries.previewContext(projectId, {
        worktree_id: worktreeId,
        query: queryText,
      });
    },
    onSuccess: (res) => dispatch({ type: 'set_preview_result', result: res }),
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Preview failed' }),
  });

  const extractMutation = useMutation({
    mutationFn: async () => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.extractFromThread(projectId, threadId ? { thread_id: threadId } : {});
    },
    onSuccess: (res) => {
      if (res.created > 0) {
        dispatch({ type: 'set_tab', tab: 'proposals' });
      }
      dispatch({ type: 'set_status', message: res.summary });
      invalidateAll();
    },
    onError: (err) => dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Extract failed' }),
  });

  const records = api && projectId ? (recordsQuery.data?.records ?? []) : fallbackRecords;
  const proposals = api && projectId ? (proposalsQuery.data?.proposals ?? []) : fallbackProposals;
  const suggestions = api && projectId ? (suggestionsQuery.data?.suggestions ?? []) : fallbackSuggestions;

  const filteredRecords = useMemo(() => {
    const q = state.searchQuery.trim().toLowerCase();
    return records.filter((r) => {
      if (state.categoryFilter !== 'all' && r.category !== state.categoryFilter) return false;
      if (!q) return true;
      return r.content.toLowerCase().includes(q) || r.category.toLowerCase().includes(q);
    });
  }, [records, state.categoryFilter, state.searchQuery]);

  return {
    state,
    dispatch,
    records,
    filteredRecords,
    proposals,
    suggestions,
    isBusy:
      createMutation.isPending ||
      approveMutation.isPending ||
      rejectMutation.isPending ||
      mergeMutation.isPending ||
      archiveMutation.isPending ||
      deleteMutation.isPending ||
      confirmSuggestionMutation.isPending ||
      dismissSuggestionMutation.isPending ||
      extractMutation.isPending,
    isPreviewLoading: previewMutation.isPending,
    isExtracting: extractMutation.isPending,
    handleCreate: () => createMutation.mutate(),
    handleExtract: () => extractMutation.mutate(),
    handleApprove: (item: ProposalQueueItemDTO) => approveMutation.mutate(item),
    handleReject: (item: ProposalQueueItemDTO, reason?: string) => rejectMutation.mutate({ item, reason }),
    handleMerge: (items: ProposalQueueItemDTO[]) => mergeMutation.mutate(items),
    handleArchive: (rec: ProjectMemoryItemDTO) => archiveMutation.mutate(rec),
    handleDelete: (rec: ProjectMemoryItemDTO) => deleteMutation.mutate(rec),
    handleConfirmSuggestion: (sug: AuditSuggestionDTO) => confirmSuggestionMutation.mutate(sug),
    handleDismissSuggestion: (sug: AuditSuggestionDTO) => dismissSuggestionMutation.mutate(sug),
    handleRunPreview: () => previewMutation.mutate(state.previewQuery),
  };
}
