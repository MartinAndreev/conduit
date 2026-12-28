import { useCallback, useEffect, useMemo, useReducer } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { NoteDTO } from '@/shared/api/types';
import { createNotesQueries } from '../api/queries';
import { createNotesCommands } from '../api/commands';

export type NotesViewMode = 'rich' | 'split' | 'raw';
export type NotesScopeFilter = 'all' | 'project' | 'thread';

export interface NotesWorkspaceState {
  selectedNoteId: string | null;
  creating: boolean;
  createScope: 'project' | 'thread';
  viewMode: NotesViewMode;
  scopeFilter: NotesScopeFilter;
  searchQuery: string;
  draftTitle: string;
  draftContent: string;
  draftPinned: boolean;
  dirty: boolean;
  linkKind: string;
  linkTarget: string;
  linkRelation: string;
  statusMessage: string | null;
}

export type NotesWorkspaceAction =
  | { type: 'select_note'; note: NoteDTO }
  | { type: 'start_create'; defaultScope: 'project' | 'thread' }
  | { type: 'set_create_scope'; scope: 'project' | 'thread' }
  | { type: 'set_view_mode'; mode: NotesViewMode }
  | { type: 'set_scope_filter'; scope: NotesScopeFilter }
  | { type: 'set_search_query'; query: string }
  | { type: 'set_draft_title'; title: string }
  | { type: 'set_draft_content'; content: string }
  | { type: 'toggle_draft_pinned' }
  | { type: 'mark_saved'; note: NoteDTO }
  | { type: 'clear_selection' }
  | { type: 'set_link_kind'; kind: string }
  | { type: 'set_link_target'; target: string }
  | { type: 'set_link_relation'; relation: string }
  | { type: 'reset_link_form' }
  | { type: 'set_status'; message: string | null };

export const initialNotesWorkspaceState: NotesWorkspaceState = {
  selectedNoteId: null,
  creating: false,
  createScope: 'thread',
  viewMode: 'rich',
  scopeFilter: 'all',
  searchQuery: '',
  draftTitle: '',
  draftContent: '',
  draftPinned: false,
  dirty: false,
  linkKind: 'file',
  linkTarget: '',
  linkRelation: 'documents',
  statusMessage: null,
};

export function notesWorkspaceReducer(
  state: NotesWorkspaceState,
  action: NotesWorkspaceAction,
): NotesWorkspaceState {
  switch (action.type) {
    case 'select_note':
      return {
        ...state,
        selectedNoteId: action.note.ID,
        creating: false,
        draftTitle: action.note.Title,
        draftContent: action.note.Content,
        draftPinned: action.note.Pinned,
        dirty: false,
        statusMessage: null,
      };
    case 'start_create':
      return {
        ...state,
        selectedNoteId: null,
        creating: true,
        createScope: action.defaultScope,
        draftTitle: '',
        draftContent: '',
        draftPinned: false,
        dirty: true,
        statusMessage: null,
      };
    case 'set_create_scope':
      return { ...state, createScope: action.scope };
    case 'set_view_mode':
      return { ...state, viewMode: action.mode };
    case 'set_scope_filter':
      return { ...state, scopeFilter: action.scope };
    case 'set_search_query':
      return { ...state, searchQuery: action.query };
    case 'set_draft_title':
      return { ...state, draftTitle: action.title, dirty: true, statusMessage: null };
    case 'set_draft_content':
      return { ...state, draftContent: action.content, dirty: true, statusMessage: null };
    case 'toggle_draft_pinned':
      return { ...state, draftPinned: !state.draftPinned, dirty: true, statusMessage: null };
    case 'mark_saved':
      return {
        ...state,
        selectedNoteId: action.note.ID,
        creating: false,
        draftTitle: action.note.Title,
        draftContent: action.note.Content,
        draftPinned: action.note.Pinned,
        dirty: false,
        statusMessage: 'Saved to Turso (MCP synced)',
      };
    case 'clear_selection':
      return {
        ...state,
        selectedNoteId: null,
        creating: false,
        draftTitle: '',
        draftContent: '',
        draftPinned: false,
        dirty: false,
      };
    case 'set_link_kind':
      return { ...state, linkKind: action.kind };
    case 'set_link_target':
      return { ...state, linkTarget: action.target };
    case 'set_link_relation':
      return { ...state, linkRelation: action.relation };
    case 'reset_link_form':
      return { ...state, linkTarget: '' };
    case 'set_status':
      return { ...state, statusMessage: action.message };
    default:
      return state;
  }
}

export interface UseNotesWorkspaceOptions {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  notes: NoteDTO[];
  initialNoteId?: string | null;
  onLocalCreate?: (title: string, content: string) => void;
  onLocalUpdate?: (note: NoteDTO, title: string, content: string) => void;
}

export function useNotesWorkspace({
  transport,
  projectId,
  threadId,
  notes,
  initialNoteId,
  onLocalCreate,
  onLocalUpdate,
}: UseNotesWorkspaceOptions) {
  const [state, dispatch] = useReducer(notesWorkspaceReducer, initialNotesWorkspaceState);
  const queryClient = useQueryClient();

  const api = useMemo(
    () =>
      transport
        ? { queries: createNotesQueries(transport), commands: createNotesCommands(transport) }
        : null,
    [transport],
  );

  // Auto-select initial or first note when notes list loads.
  useEffect(() => {
    if (state.creating) return;
    if (initialNoteId) {
      const target = notes.find((n) => n.ID === initialNoteId);
      if (target && target.ID !== state.selectedNoteId) {
        dispatch({ type: 'select_note', note: target });
        return;
      }
    }
    if (!state.selectedNoteId && notes.length > 0) {
      dispatch({ type: 'select_note', note: notes[0] });
    }
  }, [initialNoteId, notes, state.creating, state.selectedNoteId]);

  const activeNote = useMemo(
    () => notes.find((n) => n.ID === state.selectedNoteId) ?? null,
    [notes, state.selectedNoteId],
  );

  const filteredNotes = useMemo(() => {
    const q = state.searchQuery.trim().toLowerCase();
    return notes.filter((n) => {
      if (state.scopeFilter === 'project' && n.ThreadID) return false;
      if (state.scopeFilter === 'thread' && (!threadId || n.ThreadID !== threadId)) return false;
      if (!q) return true;
      return (
        n.Title.toLowerCase().includes(q) ||
        n.Content.toLowerCase().includes(q) ||
        n.Slug.toLowerCase().includes(q)
      );
    });
  }, [notes, state.scopeFilter, state.searchQuery, threadId]);

  const linksQuery = useQuery({
    queryKey: daemonKeys.noteLinks(projectId ?? '', activeNote?.ID ?? ''),
    enabled: Boolean(api && projectId && activeNote?.ID),
    queryFn: () => api!.queries.listNoteLinks(projectId!, activeNote!.ID),
  });

  const invalidateNotes = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: [...daemonKeys.all, 'thread-context'] });
    if (projectId && activeNote?.ID) {
      void queryClient.invalidateQueries({ queryKey: daemonKeys.noteLinks(projectId, activeNote.ID) });
    }
  }, [activeNote?.ID, projectId, queryClient]);

  const saveMutation = useMutation({
    mutationFn: async () => {
      const title = state.draftTitle.trim();
      if (!title) throw new Error('Note title is required');
      if (!api || !projectId) {
        if (state.creating && onLocalCreate) {
          onLocalCreate(title, state.draftContent);
          return null;
        }
        if (activeNote && onLocalUpdate) {
          onLocalUpdate(activeNote, title, state.draftContent);
          return { ...activeNote, Title: title, Content: state.draftContent, Pinned: state.draftPinned };
        }
        throw new Error('Daemon unavailable');
      }
      if (state.creating || !activeNote) {
        return api.commands.createNote(projectId, {
          thread_id: state.createScope === 'thread' ? threadId : undefined,
          title,
          content: state.draftContent,
          pinned: state.draftPinned,
        });
      }
      return api.commands.updateNote(projectId, activeNote.ID, {
        title,
        content: state.draftContent,
        pinned: state.draftPinned,
        expected_version: activeNote.Version,
      });
    },
    onSuccess: (saved) => {
      if (saved) dispatch({ type: 'mark_saved', note: saved });
      else dispatch({ type: 'set_status', message: 'Saved' });
      invalidateNotes();
    },
    onError: (err) => {
      dispatch({
        type: 'set_status',
        message: err instanceof Error ? err.message : 'Save failed',
      });
    },
  });

  const archiveMutation = useMutation({
    mutationFn: async (note: NoteDTO) => {
      if (!api || !projectId) throw new Error('Daemon unavailable');
      return api.commands.archiveNote(projectId, note.ID, note.Version);
    },
    onSuccess: () => {
      dispatch({ type: 'clear_selection' });
      invalidateNotes();
    },
    onError: (err) => {
      dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Archive failed' });
    },
  });

  const addLinkMutation = useMutation({
    mutationFn: async () => {
      if (!api || !projectId || !activeNote) throw new Error('Select a saved note first');
      if (!state.linkTarget.trim()) throw new Error('Link target is required');
      return api.commands.addNoteLink(projectId, activeNote.ID, {
        to_kind: state.linkKind,
        to_id: state.linkTarget.trim(),
        relation: state.linkRelation,
      });
    },
    onSuccess: () => {
      dispatch({ type: 'reset_link_form' });
      invalidateNotes();
    },
    onError: (err) => {
      dispatch({ type: 'set_status', message: err instanceof Error ? err.message : 'Add link failed' });
    },
  });

  const removeLinkMutation = useMutation({
    mutationFn: async (linkId: string) => {
      if (!api || !projectId || !activeNote) throw new Error('Daemon unavailable');
      return api.commands.removeNoteLink(projectId, activeNote.ID, linkId);
    },
    onSuccess: invalidateNotes,
  });

  return {
    state,
    dispatch,
    activeNote,
    filteredNotes,
    noteLinks: linksQuery.data?.links ?? [],
    isSaving: saveMutation.isPending,
    isArchiving: archiveMutation.isPending,
    isAddingLink: addLinkMutation.isPending,
    handleSave: () => saveMutation.mutate(),
    handleArchive: (note: NoteDTO) => archiveMutation.mutate(note),
    handleAddLink: () => addLinkMutation.mutate(),
    handleRemoveLink: (linkId: string) => removeLinkMutation.mutate(linkId),
  };
}
