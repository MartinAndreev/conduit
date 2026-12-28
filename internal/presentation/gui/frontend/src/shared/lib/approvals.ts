import type { ApprovalCardDTO } from '@/shared/api/types';

/** A command, address or file the harness itself asks for, not a Conduit tool call. */
export const isHarnessPermission = (card: Pick<ApprovalCardDTO, 'tool_name'>) =>
  card.tool_name === 'conduit_harness_permission';

/** A tool that a plugin gives to agents. Its name starts with `plugin__` or `pluginx__`. */
export const isPluginTool = (card: Pick<ApprovalCardDTO, 'tool_name'>) => /^pluginx?__/.test(card.tool_name);

export const approvalLabel = (card: Pick<ApprovalCardDTO, 'tool_name'>) =>
  isHarnessPermission(card) ? 'permission' : card.tool_name;
