import type { DaemonTransport } from '@/shared/api/http';
import type {
  CreateOrUpdatePRPayload,
  GeneratePRDraftDTO,
  GeneratePRDraftPayload,
  HumanMergeIntentDTO,
  HumanMergePRPayload,
  MergeIntentPayload,
  MergePRResultDTO,
  NoteDTO,
  PullRequestDetailDTO,
  ReplyPRCommentPayload,
  ReviewCommentDTO,
  TodoDTO,
} from '@/shared/api/types';

export function createInspectorCommands(transport: DaemonTransport) {
  return {
    createTodo: (projectId: string, threadId: string, payload: { title: string; details?: string; owner_bot_id?: string }) =>
      transport.request<TodoDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos`,
        payload,
      ),
    updateTodo: (
      projectId: string,
      threadId: string,
      todoId: string,
      payload: { status?: TodoDTO['Status']; title?: string; expected_version?: number },
    ) =>
      transport.request<TodoDTO>(
        'PATCH',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos/${encodeURIComponent(todoId)}`,
        payload,
      ),
    deleteTodo: (projectId: string, threadId: string, todoId: string) =>
      transport.request<{ deleted: boolean }>(
        'DELETE',
        `/api/v1/projects/${encodeURIComponent(projectId)}/threads/${encodeURIComponent(threadId)}/todos/${encodeURIComponent(todoId)}`,
      ),
    createNote: (projectId: string, payload: { thread_id?: string; title: string; content: string; pinned?: boolean }) =>
      transport.request<NoteDTO>('POST', `/api/v1/projects/${encodeURIComponent(projectId)}/notes`, payload),
    updateNote: (
      projectId: string,
      noteId: string,
      payload: { title: string; content: string; pinned?: boolean; expected_version?: number },
    ) =>
      transport.request<NoteDTO>(
        'PUT',
        `/api/v1/projects/${encodeURIComponent(projectId)}/notes/${encodeURIComponent(noteId)}`,
        payload,
      ),
    createOrUpdatePR: (projectId: string, payload: CreateOrUpdatePRPayload) =>
      transport.request<PullRequestDetailDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests`,
        payload,
      ),
    generatePRDraft: (projectId: string, payload: GeneratePRDraftPayload) =>
      transport.request<GeneratePRDraftDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests/generate-draft`,
        payload,
      ),
    replyPRComment: (projectId: string, number: number, payload: ReplyPRCommentPayload) =>
      transport.request<ReviewCommentDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests/${number}/comments`,
        payload,
      ),
    prepareMergeIntent: (projectId: string, number: number, payload: MergeIntentPayload) =>
      transport.request<HumanMergeIntentDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests/${number}/merge-intent`,
        payload,
        { 'X-Conduit-Actor': 'human' },
      ),
    mergePRHuman: (projectId: string, number: number, payload: HumanMergePRPayload) =>
      transport.request<MergePRResultDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/pull-requests/${number}/merge`,
        payload,
        { 'X-Conduit-Actor': 'human' },
      ),
  };
}
