import type { DaemonTransport } from '@/shared/api/http';
import type { CreateTerminalPayload, TerminalSessionDTO, UpdateTerminalPayload } from '@/shared/api/types';

export function createTerminalCommands(transport: DaemonTransport) {
  return {
    createTerminal: (projectId: string, payload: CreateTerminalPayload) =>
      transport.request<{ terminal: TerminalSessionDTO }>(
        'POST',
        `/api/v1/projects/${encodeURIComponent(projectId)}/terminals`,
        payload,
      ),
    writeTerminalInput: (terminalId: string, data: string) =>
      transport.request<{ terminal: TerminalSessionDTO }>(
        'POST',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}/input`,
        { data },
      ),
    resizeTerminal: (terminalId: string, cols: number, rows: number) =>
      transport.request<{ terminal: TerminalSessionDTO }>(
        'POST',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}/resize`,
        { cols, rows },
      ),
    updateTerminal: (terminalId: string, payload: UpdateTerminalPayload) =>
      transport.request<{ terminal: TerminalSessionDTO }>(
        'PATCH',
        `/api/v1/terminals/${encodeURIComponent(terminalId)}`,
        payload,
      ),
    closeTerminal: (terminalId: string) =>
      transport.request<{ closed: boolean }>('DELETE', `/api/v1/terminals/${encodeURIComponent(terminalId)}`),
  };
}
