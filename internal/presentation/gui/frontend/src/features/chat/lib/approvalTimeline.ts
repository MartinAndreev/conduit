import { pluginOfAuthor } from '@/shared/lib/pluginMessages';
import type { ApprovalCardDTO, ChatMessageDTO } from '@/shared/api/types';

export type MergedApprovalState = 'pending' | 'approved' | 'auto_approved' | 'dismissed' | 'failed' | 'expired';

export interface MergedApprovalEntry {
  id: string;
  state: MergedApprovalState;
  stateLabel: string;
  botId?: string;
  toolName?: string;
  summary: string;
  shortSummary: string;
  rationale?: string;
  argumentsText?: string;
  resolutionNote?: string;
  createdAt: string;
  resolvedAt?: string;
  card?: ApprovalCardDTO;
}

const APPROVAL_NOTICE_RE = /^\[Approval ([^:\]]+):\s*(apr-[^\]]+)\]\s*([\s\S]*)$/;

interface ParsedApprovalNotice {
  id: string;
  kindRaw: string;
  state: MergedApprovalState;
  summary: string;
  botId?: string;
  toolName?: string;
  argumentsText?: string;
  rationale?: string;
  resolutionNote?: string;
}

function classifyNoticeState(kindRaw: string): MergedApprovalState {
  const lower = kindRaw.trim().toLowerCase();
  if (lower.includes('auto-approved') || lower.includes('auto_approved')) return 'auto_approved';
  if (lower.includes('connector unavailable') || lower.includes('failed')) return 'failed';
  if (lower.includes('expired')) return 'expired';
  if (lower.includes('dismissed')) return 'dismissed';
  if (lower.includes('executed') || lower.includes('approved')) return 'approved';
  return 'pending';
}

function classifyCardState(status: ApprovalCardDTO['status']): MergedApprovalState {
  switch (status) {
    case 'executed':
    case 'executing':
      return 'approved';
    case 'dismissed':
      return 'dismissed';
    case 'expired':
      return 'expired';
    case 'failed':
    case 'connector_unavailable':
      return 'failed';
    default:
      return 'pending';
  }
}

export function approvalStateLabel(state: MergedApprovalState): string {
  switch (state) {
    case 'auto_approved':
      return 'Auto-approved';
    case 'approved':
      return 'Approved';
    case 'dismissed':
      return 'Dismissed';
    case 'failed':
      return 'Failed';
    case 'expired':
      return 'Expired';
    default:
      return 'Pending';
  }
}

export function compactApprovalSummary(raw: string, maxChars = 110): string {
  const cleaned = raw
    .replace(/\s*\(outside the sandbox\)\s*/gi, ' ')
    .replace(/\s*\(approved by [^)]+\)\s*$/i, '')
    .replace(/\s*\(auto-approved by rule:[^)]+\)\s*$/i, '')
    .replace(/\s*\(not answered while the bot was waiting\)\s*$/i, '')
    .replace(/\s+/g, ' ')
    .trim();
  if (cleaned.length <= maxChars) return cleaned;
  return `${cleaned.slice(0, maxChars - 1).trimEnd()}…`;
}

export function parseApprovalSystemMessage(content: string): ParsedApprovalNotice | null {
  const match = APPROVAL_NOTICE_RE.exec(content.trim());
  if (!match) return null;
  const kindRaw = match[1].trim();
  const id = match[2].trim();
  const rest = match[3].trim();
  const state = classifyNoticeState(kindRaw);

  if (state === 'pending') {
    const lines = rest.split('\n');
    const summary = (lines[0] ?? '').trim();
    let botId: string | undefined;
    let toolName: string | undefined;
    let argumentsText: string | undefined;
    let rationale: string | undefined;

    for (let i = 1; i < lines.length; i += 1) {
      const line = lines[i].trim();
      if (!line) continue;
      if (line.startsWith('Requested by:')) {
        botId = line.slice('Requested by:'.length).trim().replace(/^@/, '');
      } else if (line.startsWith('Tool:')) {
        const toolMatch = /Tool:\s*([^|]+)/.exec(line);
        if (toolMatch) toolName = toolMatch[1].trim();
        const reqMatch = /Requested by:\s*([^|]+)/.exec(line);
        if (reqMatch) botId = reqMatch[1].trim().replace(/^@/, '');
      } else if (line.startsWith('Arguments:')) {
        argumentsText = line.slice('Arguments:'.length).trim();
      } else if (line.startsWith('Agent rationale (untrusted):')) {
        rationale = line.slice('Agent rationale (untrusted):'.length).trim();
      } else if (argumentsText && !rationale) {
        argumentsText += `\n${line}`;
      } else if (rationale) {
        rationale += `\n${line}`;
      }
    }

    return { id, kindRaw, state, summary, botId, toolName, argumentsText, rationale };
  }

  let summary = rest;
  let botId: string | undefined;
  let resolutionNote: string | undefined;
  const autoMatch = /\(auto-approved by rule:\s*([^|)]+?)(?:\s*\|\s*bot:\s*@?([^)]+))?\)\s*$/i.exec(summary);
  const approvedByMatch = /\(approved by ([^)]+)\)\s*$/i.exec(summary);
  if (autoMatch) {
    resolutionNote = `Auto-approved by rule: ${autoMatch[1].trim()}`;
    if (autoMatch[2]) botId = autoMatch[2].trim().replace(/^@/, '');
    summary = summary.slice(0, autoMatch.index).trim();
  } else if (approvedByMatch) {
    resolutionNote = `Approved by ${approvedByMatch[1].trim()}`;
    summary = summary.slice(0, approvedByMatch.index).trim();
  } else if (state === 'dismissed') {
    const dashIdx = summary.lastIndexOf(' — ');
    if (dashIdx > 0) {
      resolutionNote = summary.slice(dashIdx + 3).trim();
      summary = summary.slice(0, dashIdx).trim();
    }
  } else if (state === 'expired') {
    const expIdx = summary.lastIndexOf(' (not answered');
    if (expIdx > 0) {
      resolutionNote = summary.slice(expIdx + 2, summary.endsWith(')') ? -1 : undefined).trim();
      summary = summary.slice(0, expIdx).trim();
    }
  }

  return { id, kindRaw, state, summary, botId, resolutionNote };
}

/**
 * The approvals to show in the open chat: those asked in it, and all others of
 * its thread. The home chat and private chats have no thread.
 */
export function approvalsOfChat(
  approvals: ApprovalCardDTO[],
  messages: ChatMessageDTO[],
  threadId: string | undefined,
): ApprovalCardDTO[] {
  const conversationId = messages.at(-1)?.conversation_id;
  return approvals.filter((card) => {
    if (card.conversation_id && card.conversation_id === conversationId) return true;
    if (card.thread_id) return card.thread_id === threadId;
    return !card.conversation_id && threadId !== undefined;
  });
}

export type MergedTimelineItem =
  | { kind: 'message'; key: string; msg: ChatMessageDTO }
  | { kind: 'approval_entry'; key: string; entry: MergedApprovalEntry };

/**
 * Merges `[Approval Required: apr-...]` and `[Approval Executed/Dismissed/...: apr-...]`
 * system notices together with live `ApprovalCardDTO` records into one compact,
 * color-coded timeline item per approval ID.
 */
export function buildMergedApprovalTimeline(
  messages: ChatMessageDTO[],
  approvals: ApprovalCardDTO[],
): MergedTimelineItem[] {
  const cardById = new Map<string, ApprovalCardDTO>();
  for (const card of approvals) {
    cardById.set(card.id, card);
  }

  const out: MergedTimelineItem[] = [];
  const entryById = new Map<string, MergedApprovalEntry>();

  for (const msg of messages) {
    // A plugin could write a text that looks like an approval.
    if (msg.author_kind === 'system' && pluginOfAuthor(msg.author_id) === null) {
      const parsed = parseApprovalSystemMessage(msg.content);
      if (parsed) {
        const liveCard = cardById.get(parsed.id);
        const existing = entryById.get(parsed.id);

        if (!existing) {
          const state = liveCard ? classifyCardState(liveCard.status) : parsed.state;
          const fullSummary = (liveCard?.summary || parsed.summary || '').trim();
          const entry: MergedApprovalEntry = {
            id: parsed.id,
            state,
            stateLabel: approvalStateLabel(state),
            botId: (liveCard?.bot_id || parsed.botId || '').replace(/^@/, '') || undefined,
            toolName: liveCard?.tool_name || parsed.toolName,
            summary: fullSummary,
            shortSummary: compactApprovalSummary(fullSummary),
            rationale: liveCard?.agent_rationale || parsed.rationale,
            argumentsText: parsed.argumentsText,
            resolutionNote:
              parsed.resolutionNote ||
              liveCard?.dismiss_reason ||
              liveCard?.error_message ||
              (liveCard?.decided_by ? `Approved by ${liveCard.decided_by}` : undefined),
            createdAt: liveCard?.created_at || msg.created_at,
            resolvedAt: state === 'pending' ? undefined : msg.created_at,
            card: liveCard,
          };
          entryById.set(parsed.id, entry);
          out.push({ kind: 'approval_entry', key: `apr-entry:${parsed.id}`, entry });
        } else {
          // Merge subsequent resolution notice (e.g. Executed/Dismissed) into the SAME single row.
          const nextState = liveCard ? classifyCardState(liveCard.status) : parsed.state;
          existing.state = nextState;
          existing.stateLabel = approvalStateLabel(nextState);
          if (!existing.botId && parsed.botId) existing.botId = parsed.botId;
          if (!existing.toolName && parsed.toolName) existing.toolName = parsed.toolName;
          if (!existing.rationale && parsed.rationale) existing.rationale = parsed.rationale;
          if (!existing.argumentsText && parsed.argumentsText) existing.argumentsText = parsed.argumentsText;
          if (!existing.summary && parsed.summary) {
            existing.summary = parsed.summary;
            existing.shortSummary = compactApprovalSummary(parsed.summary);
          }
          if (parsed.resolutionNote) existing.resolutionNote = parsed.resolutionNote;
          if (nextState !== 'pending') {
            existing.resolvedAt = msg.created_at;
          }
          if (liveCard) existing.card = liveCard;
        }
        continue;
      }
    }
    out.push({ kind: 'message', key: `msg:${msg.id}`, msg });
  }

  // Append any pending live approval cards whose system notice has not landed in messages yet.
  for (const card of approvals) {
    if (card.status !== 'pending' || entryById.has(card.id)) continue;
    const entry: MergedApprovalEntry = {
      id: card.id,
      state: 'pending',
      stateLabel: 'Pending',
      botId: card.bot_id.replace(/^@/, '') || undefined,
      toolName: card.tool_name,
      summary: card.summary,
      shortSummary: compactApprovalSummary(card.summary),
      rationale: card.agent_rationale,
      createdAt: card.created_at,
      card,
    };
    entryById.set(card.id, entry);
    out.push({ kind: 'approval_entry', key: `apr-entry:${card.id}`, entry });
  }

  return out;
}
