import type { DaemonTransport } from '@/shared/api/http';
import type { CrossLinkDTO, NoteDTO } from '@/shared/api/types';

export function createNotesCommands(transport: DaemonTransport) {
  return {
    createNote: (
      projectId: string,
      payload: { thread_id?: string; slug?: string; title: string; content: string; pinned?: boolean },
    ) =>
      transport.request<NoteDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes`,
        payload,
      ),
    updateNote: (
      projectId: string,
      noteId: string,
      payload: { title: string; content: string; pinned: boolean; expected_version: number },
    ) =>
      transport.request<NoteDTO>(
        'PUT',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}`,
        payload,
      ),
    archiveNote: (projectId: string, noteId: string, expectedVersion: number) =>
      transport.request<NoteDTO>(
        'DELETE',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}?expected_version=${expectedVersion}`,
      ),
    addNoteLink: (
      projectId: string,
      noteId: string,
      payload: { to_kind: string; to_id: string; relation?: string },
    ) =>
      transport.request<CrossLinkDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}/links`,
        payload,
      ),
    removeNoteLink: (projectId: string, noteId: string, linkId: string) =>
      transport.request<{ deleted: boolean }>(
        'DELETE',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}/links/${encodeURIComponent(linkId)}`,
      ),
  };
}
