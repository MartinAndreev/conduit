import type { DaemonTransport } from '@/shared/api/http';
import type { CrossLinkDTO, NoteDTO } from '@/shared/api/types';

export function createNotesQueries(transport: DaemonTransport) {
  return {
    listNotes: (projectId: string, opts?: { threadId?: string; scope?: 'all' | 'project'; query?: string }) => {
      const params = new URLSearchParams();
      if (opts?.threadId) params.set('thread_id', opts.threadId);
      if (opts?.scope === 'project') params.set('scope', 'project');
      if (opts?.query?.trim()) params.set('q', opts.query.trim());
      const q = params.toString() ? `?${params}` : '';
      return transport.request<{ notes: NoteDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes${q}`,
      );
    },
    listNoteLinks: (projectId: string, noteId: string) =>
      transport.request<{ links: CrossLinkDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}/links`,
      ),
  };
}
