import { useReducer } from 'react';
import type { NoteDTO } from '@/shared/api/types';

export interface InspectorDraftState {
  newTodoTitle: string;
  editingNoteId: string | null;
  noteTitle: string;
  noteContent: string;
  creatingNote: boolean;
}

export type InspectorDraftAction =
  | { type: 'set_new_todo_title'; title: string }
  | { type: 'clear_new_todo_title' }
  | { type: 'start_create_note' }
  | { type: 'start_edit_note'; note: NoteDTO }
  | { type: 'set_note_title'; title: string }
  | { type: 'set_note_content'; content: string }
  | { type: 'close_note_editor' };

export const initialInspectorDraftState: InspectorDraftState = {
  newTodoTitle: '',
  editingNoteId: null,
  noteTitle: '',
  noteContent: '',
  creatingNote: false,
};

export function inspectorDraftReducer(
  state: InspectorDraftState,
  action: InspectorDraftAction,
): InspectorDraftState {
  switch (action.type) {
    case 'set_new_todo_title':
      return { ...state, newTodoTitle: action.title };
    case 'clear_new_todo_title':
      return { ...state, newTodoTitle: '' };
    case 'start_create_note':
      return { ...state, creatingNote: true, editingNoteId: null, noteTitle: '', noteContent: '' };
    case 'start_edit_note':
      return {
        ...state,
        creatingNote: false,
        editingNoteId: action.note.ID,
        noteTitle: action.note.Title,
        noteContent: action.note.Content,
      };
    case 'set_note_title':
      return { ...state, noteTitle: action.title };
    case 'set_note_content':
      return { ...state, noteContent: action.content };
    case 'close_note_editor':
      return { ...state, creatingNote: false, editingNoteId: null };
    default:
      return state;
  }
}

export function useInspectorState() {
  return useReducer(inspectorDraftReducer, initialInspectorDraftState);
}
