import type { CollapsibleEntryDTO } from '@/shared/api/types';

export type ActivityCategory = 'reasoning' | 'read' | 'search' | 'edit' | 'command' | 'tool';

export interface ActivitySummary {
  headline: string;
  totalCount: number;
  failedCount: number;
  totalDurationMs: number;
}

export function classifyActivityEntry(entry: CollapsibleEntryDTO): ActivityCategory {
  const kind = (entry.kind || '').toLowerCase();
  const label = formatActivityLabel(entry).toLowerCase();

  if (kind === 'reasoning' || label.includes('reasoning') || label === 'thinking') {
    return 'reasoning';
  }
  if (kind === 'command' || /(^|[_\s-])(bash|shell|exec|terminal_run|run_command)($|[_\s-])/.test(label)) {
    return 'command';
  }
  if (/(^|[_\s-])(edit|write|patch|notebookedit|update_todo|notes_write|update_bot_memory)($|[_\s-])/.test(label)) {
    return 'edit';
  }
  if (/(^|[_\s-])(glob|grep|search|find|toolsearch)($|[_\s-])/.test(label)) {
    return 'search';
  }
  if (/(^|[_\s-])(read|view_file|list_dir|get_thread_context|notes_read|read_todo|read_bot_memory)($|[_\s-])/.test(label)) {
    return 'read';
  }
  return 'tool';
}

export function formatActivityLabel(entry: CollapsibleEntryDTO): string {
  const raw = (entry.label || '').trim();
  if (!raw) return 'Step';
  if (/^reasoning summary$/i.test(raw)) {
    return 'Reasoning';
  }
  // Strip verbose harness MCP namespace prefixes like "mcp__conduit__conduit_notes_read".
  return raw.replace(/^mcp__[a-zA-Z0-9_-]+__/, '');
}

/**
 * Coalesces consecutive fragmented reasoning entries (e.g. historical streamed
 * token deltas followed by a final full snapshot) into single readable entries.
 */
export function coalesceActivityEntries(entries: CollapsibleEntryDTO[]): CollapsibleEntryDTO[] {
  const result: CollapsibleEntryDTO[] = [];

  for (const entry of entries) {
    if (classifyActivityEntry(entry) !== 'reasoning') {
      result.push(entry);
      continue;
    }

    const detail = entry.detail ?? '';
    const prev = result[result.length - 1];
    if (prev && classifyActivityEntry(prev) === 'reasoning') {
      const prevText = prev.detail ?? '';
      const trimmedPrev = prevText.trim();
      const trimmedNext = detail.trim();

      if (!trimmedNext) {
        continue;
      }
      if (!trimmedPrev) {
        result[result.length - 1] = { ...prev, detail };
        continue;
      }
      // If the new entry is the complete snapshot matching or extending the accumulated deltas, replace cleanly.
      if (trimmedNext === trimmedPrev || trimmedNext.startsWith(trimmedPrev)) {
        result[result.length - 1] = { ...prev, detail: trimmedNext };
        continue;
      }
      // Otherwise append as continuation token chunk.
      result[result.length - 1] = { ...prev, detail: prevText + detail };
      continue;
    }

    result.push({ ...entry });
  }

  return result.map((entry) =>
    classifyActivityEntry(entry) === 'reasoning' && entry.detail
      ? { ...entry, detail: entry.detail.trim() }
      : entry,
  );
}

function plural(n: number, singular: string, pluralWord: string): string {
  return `${n} ${n === 1 ? singular : pluralWord}`;
}

function joinNatural(parts: string[]): string {
  if (parts.length === 0) return '';
  if (parts.length === 1) return parts[0];
  if (parts.length === 2) return `${parts[0]} and ${parts[1]}`;
  return `${parts.slice(0, -1).join(', ')}, and ${parts[parts.length - 1]}`;
}

export function summarizeActivityEntries(entries: CollapsibleEntryDTO[]): ActivitySummary {
  const counts: Record<ActivityCategory, number> = {
    read: 0,
    edit: 0,
    search: 0,
    tool: 0,
    command: 0,
    reasoning: 0,
  };
  let failedCount = 0;
  let totalDurationMs = 0;

  for (const entry of entries) {
    counts[classifyActivityEntry(entry)]++;
    const st = (entry.status || '').toLowerCase();
    if (st === 'failed' || st === 'error' || st === 'denied') {
      failedCount++;
    }
    if (entry.duration_ms && entry.duration_ms > 0) {
      totalDurationMs += entry.duration_ms;
    }
  }

  const clauses: string[] = [];
  if (counts.read > 0) clauses.push(`read ${plural(counts.read, 'item', 'items')}`);
  if (counts.edit > 0) clauses.push(`edited ${plural(counts.edit, 'file', 'files')}`);
  if (counts.search > 0) clauses.push(`searched ${plural(counts.search, 'time', 'times')}`);
  if (counts.tool > 0) clauses.push(`used ${plural(counts.tool, 'tool', 'tools')}`);
  if (counts.command > 0) clauses.push(`ran ${plural(counts.command, 'command', 'commands')}`);
  if (counts.reasoning > 0) clauses.push(plural(counts.reasoning, 'reasoning step', 'reasoning steps'));

  const joined = joinNatural(clauses) || plural(entries.length, 'step', 'steps');
  const headline = joined.charAt(0).toUpperCase() + joined.slice(1);

  return {
    headline,
    totalCount: entries.length,
    failedCount,
    totalDurationMs,
  };
}
