import type { DaemonTransport } from '@/shared/api/http';
import type {
  FileContentDTO,
  LSPRenameResultDTO,
  LSPSyncResultDTO,
  ReplaceResponseDTO,
  TreeEntryDTO,
} from '@/shared/api/types';

export function createEditorCommands(transport: DaemonTransport) {
  return {
    saveFile: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; expected_hash?: string },
    ) =>
      transport.request<FileContentDTO>(
        'PUT',
        `/api/v1/projects/${encodeURIComponent(projectId)}/file`,
        payload,
      ),
    createEntry: (
      projectId: string,
      payload: { worktree_id?: string; path: string; is_dir?: boolean; content?: string },
    ) =>
      transport.request<TreeEntryDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files/create`,
        payload,
      ),
    renameEntry: (
      projectId: string,
      payload: { worktree_id?: string; old_path: string; new_path: string },
    ) =>
      transport.request<TreeEntryDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files/rename`,
        payload,
      ),
    deleteEntry: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return transport.request<{ deleted: boolean; path: string }>(
        'DELETE',
        `/api/v1/projects/${encodeURIComponent(projectId)}/file?${params}`,
      );
    },
    replaceInFiles: (
      projectId: string,
      payload: {
        worktree_id?: string;
        query: string;
        replacement: string;
        case_sensitive?: boolean;
        regex?: boolean;
        whole_word?: boolean;
        include_glob?: string;
        exclude_glob?: string;
        paths?: string[];
      },
    ) =>
      transport.request<ReplaceResponseDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/search/replace`,
        payload,
      ),
    gitDiscard: (
      projectId: string,
      payload: { worktree_id?: string; paths?: string[]; all?: boolean },
    ) =>
      transport.request<{ discarded: boolean }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/git/discard`,
        payload,
      ),
    syncLspDocument: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; saved?: boolean },
    ) =>
      transport.request<LSPSyncResultDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/sync`,
        payload,
      ),
    lspRename: (
      projectId: string,
      payload: {
        worktree_id?: string;
        path: string;
        content: string;
        line: number;
        character: number;
        new_name: string;
        apply?: boolean;
      },
    ) =>
      transport.request<LSPRenameResultDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/rename`,
        payload,
      ),
  };
}
