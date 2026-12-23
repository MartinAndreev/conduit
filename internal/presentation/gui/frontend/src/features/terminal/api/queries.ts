import type { DaemonTransport } from '@/shared/api/http';
import type { TerminalSessionDTO } from '@/shared/api/types';

export function createTerminalQueries(transport: DaemonTransport) {
  return {
    listTerminals: (projectId: string, threadId?: string, worktreeId?: string) => {
      const params = new URLSearchParams();
      if (threadId) params.set('thread_id', threadId);
      if (worktreeId) params.set('worktree_id', worktreeId);
      const q = params.toString();
      return transport.request<{ terminals: TerminalSessionDTO[] }>(
        'GET',
        `/api/v1/projects/${encodeURIComponent(projectId)}/terminals${q ? `?${q}` : ''}`,
      );
    },
    readTerminalOutput: (terminalId: string, tailLines = 200, raw = false) =>
      transport.request<{
        terminal_id: string;
        status: string;
        exit_code?: number;
        last_seq: number;
        content: string;
        truncated: boolean;
      }>(
        'GET',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}/output?tail_lines=${tailLines}${raw ? '&raw=true' : ''}`,
      ),
  };
}
