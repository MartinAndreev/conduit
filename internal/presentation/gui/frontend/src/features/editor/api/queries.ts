import type { DaemonTransport } from '@/shared/api/http';
import type {
  ChangesSummaryDTO,
  FileContentDTO,
  FileDiffDTO,
  FileIndexResponseDTO,
  FileTreeResponse,
  LSPCodeActionDTO,
  LSPCompletionItemDTO,
  LSPDiagnosticDTO,
  LSPDocumentSymbolDTO,
  LSPFormatResultDTO,
  LSPHoverResultDTO,
  LSPLocationDTO,
  LSPProfileDTO,
  LSPRangeDTO,
  LSPSignatureHelpDTO,
  SearchOptionsDTO,
  SearchResponseDTO,
} from '@/shared/api/types';

export function createEditorQueries(transport: DaemonTransport) {
  return {
    listFiles: (projectId: string, worktreeId?: string, relPath = '', depth = 4) => {
      const params = new URLSearchParams({ depth: String(depth) });
      if (worktreeId) params.set('worktree_id', worktreeId);
      if (relPath) params.set('path', relPath);
      return transport.request<FileTreeResponse>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files?${params}`,
      );
    },
    listFileIndex: (projectId: string, worktreeId?: string, limit = 5000) => {
      const params = new URLSearchParams({ limit: String(limit) });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return transport.request<FileIndexResponseDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/files/index?${params}`,
      );
    },
    readFile: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return transport.request<FileContentDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/file?${params}`,
      );
    },
    searchFiles: (
      projectId: string,
      query: string,
      worktreeId?: string,
      limit = 150,
      options?: SearchOptionsDTO,
    ) => {
      const params = new URLSearchParams({ q: query, limit: String(options?.limit ?? limit) });
      if (worktreeId) params.set('worktree_id', worktreeId);
      if (options?.case_sensitive) params.set('case_sensitive', 'true');
      if (options?.regex) params.set('regex', 'true');
      if (options?.whole_word) params.set('whole_word', 'true');
      if (options?.include_glob?.trim()) params.set('include_glob', options.include_glob.trim());
      if (options?.exclude_glob?.trim()) params.set('exclude_glob', options.exclude_glob.trim());
      return transport.request<SearchResponseDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/search?${params}`,
      );
    },
    listChanges: (projectId: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (worktreeId) params.set('worktree_id', worktreeId);
      const q = params.toString() ? `?${params}` : '';
      return transport.request<ChangesSummaryDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/changes${q}`,
      );
    },
    readFileDiff: (projectId: string, relPath: string, worktreeId?: string) => {
      const params = new URLSearchParams({ path: relPath });
      if (worktreeId) params.set('worktree_id', worktreeId);
      return transport.request<FileDiffDTO>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/diff?${params}`,
      );
    },
    listLspProfiles: (projectId?: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (projectId) params.set('project_id', projectId);
      if (worktreeId) params.set('worktree_id', worktreeId);
      const q = params.toString() ? `?${params}` : '';
      return transport.request<{ profiles: LSPProfileDTO[] }>('GET', `/api/v1/lsp/profiles${q}`);
    },
    lspComplete: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; line: number; character: number },
    ) =>
      transport.request<{ items: LSPCompletionItemDTO[] }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/complete`,
        payload,
      ),
    lspDefinition: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; line: number; character: number },
    ) =>
      transport.request<{ locations: LSPLocationDTO[] }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/definition`,
        payload,
      ),
    lspHover: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; line: number; character: number },
    ) =>
      transport.request<{ hover: LSPHoverResultDTO | null }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/hover`,
        payload,
      ),
    lspSignatureHelp: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; line: number; character: number },
    ) =>
      transport.request<{ signature: LSPSignatureHelpDTO | null }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/signature-help`,
        payload,
      ),
    lspFormat: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string; tab_size?: number; insert_spaces?: boolean },
    ) =>
      transport.request<LSPFormatResultDTO>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/format`,
        payload,
      ),
    lspCodeActions: (
      projectId: string,
      payload: {
        worktree_id?: string;
        path: string;
        content: string;
        range: LSPRangeDTO;
        diagnostics?: LSPDiagnosticDTO[];
      },
    ) =>
      transport.request<{ actions: LSPCodeActionDTO[] }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/code-actions`,
        payload,
      ),
    lspReferences: (
      projectId: string,
      payload: {
        worktree_id?: string;
        path: string;
        content: string;
        line: number;
        character: number;
        include_declaration?: boolean;
      },
    ) =>
      transport.request<{ locations: LSPLocationDTO[] }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/references`,
        payload,
      ),
    lspSymbols: (
      projectId: string,
      payload: { worktree_id?: string; path: string; content: string },
    ) =>
      transport.request<{ symbols: LSPDocumentSymbolDTO[] }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/lsp/symbols`,
        payload,
      ),
  };
}
