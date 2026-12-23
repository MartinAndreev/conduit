import type { DaemonTransport } from '@/shared/api/http';
import { createBotsCommands, createBotsQueries } from '@/features/bots';
import { createChatCommands, createChatQueries } from '@/features/chat';
import { createEditorCommands, createEditorQueries } from '@/features/editor';
import { createInspectorCommands, createInspectorQueries } from '@/features/inspector';
import { createNotificationCommands, createNotificationQueries } from '@/features/notifications';
import { createTerminalCommands, createTerminalQueries } from '@/features/terminal';
import { createUsageQueries } from '@/features/usage';
import { createWorkbenchEndpoints } from './endpoints';

/**
 * Composes every bounded-context feature's CQRS queries and commands over a
 * single shared DaemonTransport without violating shared -> features direction.
 */
export function createWorkbenchClient(transport: DaemonTransport) {
  const wb = createWorkbenchEndpoints(transport);
  return {
    transport,
    queries: {
      ...wb.queries,
      ...createBotsQueries(transport),
      ...createChatQueries(transport),
      ...createEditorQueries(transport),
      ...createInspectorQueries(transport),
      ...createNotificationQueries(transport),
      ...createTerminalQueries(transport),
      ...createUsageQueries(transport),
    },
    commands: {
      ...wb.commands,
      ...createBotsCommands(transport),
      ...createChatCommands(transport),
      ...createEditorCommands(transport),
      ...createInspectorCommands(transport),
      ...createNotificationCommands(transport),
      ...createTerminalCommands(transport),
    },
  };
}

export type WorkbenchClient = ReturnType<typeof createWorkbenchClient>;
