import { useMemo, useReducer } from 'react';
import type { BotGroupDTO, EffectiveBotProfile } from '@/shared/api/types';
import type { NormalizedCropRect } from '../lib/annotationPacket';

export interface MentionCandidate {
  handle: string;
  label: string;
  sub: string;
}

export interface AnnotationComposerState {
  noteText: string;
  cursorPos: number;
  mentionIndex: number;
  mentionDismissed: boolean;
  includeLogs: boolean;
  cropMode: 'full' | 'element' | 'region';
  dragOrigin: { x: number; y: number } | null;
  cropRect: NormalizedCropRect | null;
  sending: boolean;
  sendError: string | null;
}

export type AnnotationComposerAction =
  | { type: 'set_note'; text: string; cursorPos?: number }
  | { type: 'set_cursor'; cursorPos: number }
  | { type: 'move_mention'; delta: number; count: number }
  | { type: 'set_mention_index'; index: number }
  | { type: 'dismiss_mention' }
  | { type: 'toggle_include_logs' }
  | { type: 'set_crop_mode'; mode: 'full' | 'element' | 'region' }
  | { type: 'start_crop'; x: number; y: number }
  | { type: 'update_crop'; x: number; y: number }
  | { type: 'finish_crop' }
  | { type: 'clear_crop' }
  | { type: 'set_sending'; sending: boolean }
  | { type: 'set_send_error'; error: string | null };

export const initialAnnotationComposerState: AnnotationComposerState = {
  noteText: '',
  cursorPos: 0,
  mentionIndex: 0,
  mentionDismissed: false,
  includeLogs: true,
  cropMode: 'full',
  dragOrigin: null,
  cropRect: null,
  sending: false,
  sendError: null,
};

export function annotationComposerReducer(
  state: AnnotationComposerState,
  action: AnnotationComposerAction,
): AnnotationComposerState {
  switch (action.type) {
    case 'set_note':
      return {
        ...state,
        noteText: action.text,
        cursorPos: action.cursorPos ?? action.text.length,
        mentionIndex: 0,
        mentionDismissed: false,
        sendError: null,
      };
    case 'set_cursor':
      return {
        ...state,
        cursorPos: Math.max(0, Math.min(state.noteText.length, action.cursorPos)),
      };
    case 'move_mention':
      if (action.count <= 0) return state;
      return {
        ...state,
        mentionIndex: (state.mentionIndex + action.delta + action.count) % action.count,
      };
    case 'set_mention_index':
      return { ...state, mentionIndex: action.index };
    case 'dismiss_mention':
      return { ...state, mentionDismissed: true };
    case 'toggle_include_logs':
      return { ...state, includeLogs: !state.includeLogs };
    case 'set_crop_mode':
      return {
        ...state,
        cropMode: action.mode,
        dragOrigin: null,
        cropRect: action.mode === 'region' ? state.cropRect : null,
      };
    case 'start_crop':
      return {
        ...state,
        dragOrigin: { x: action.x, y: action.y },
        cropRect: { x: action.x, y: action.y, width: 0, height: 0 },
      };
    case 'update_crop': {
      if (!state.dragOrigin) return state;
      const x = Math.min(state.dragOrigin.x, action.x);
      const y = Math.min(state.dragOrigin.y, action.y);
      const width = Math.abs(action.x - state.dragOrigin.x);
      const height = Math.abs(action.y - state.dragOrigin.y);
      return { ...state, cropRect: { x, y, width, height } };
    }
    case 'finish_crop':
      return {
        ...state,
        dragOrigin: null,
        cropRect:
          state.cropRect && state.cropRect.width > 0.02 && state.cropRect.height > 0.02
            ? state.cropRect
            : null,
      };
    case 'clear_crop':
      return { ...state, dragOrigin: null, cropRect: null };
    case 'set_sending':
      return { ...state, sending: action.sending, sendError: action.sending ? null : state.sendError };
    case 'set_send_error':
      return { ...state, sending: false, sendError: action.error };
    default:
      return state;
  }
}

export function extractInlineMentionCandidates(
  text: string,
  bots: EffectiveBotProfile[],
  groups: BotGroupDTO[],
  dismissed: boolean,
  cursorPos: number = text.length,
): MentionCandidate[] {
  if (dismissed) return [];
  const beforeCursor = text.slice(0, Math.max(0, Math.min(text.length, cursorPos)));
  const match = /(?:^|\s)@([a-zA-Z0-9_-]*)$/.exec(beforeCursor);
  if (!match) return [];
  const q = (match[1] ?? '').toLowerCase();
  const all: MentionCandidate[] = [
    ...bots.map((b) => ({ handle: b.handle, label: b.name, sub: b.role })),
    ...groups.map((g) => ({
      handle: `@${g.id}`,
      label: g.name,
      sub: `group (${g.members.length})`,
    })),
  ];
  return all.filter(
    (c) => c.handle.toLowerCase().includes(`@${q}`) || c.label.toLowerCase().includes(q),
  );
}

export function applyInlineMentionAtCursor(
  text: string,
  handle: string,
  cursorPos: number = text.length,
): { text: string; cursorPos: number } {
  const safePos = Math.max(0, Math.min(text.length, cursorPos));
  const before = text.slice(0, safePos);
  const after = text.slice(safePos);
  const replaced = before.replace(/(?:^|\s)@([a-zA-Z0-9_-]*)$/, (m) => {
    const lead = /^\s/.test(m) ? m[0] : '';
    return `${lead}${handle} `;
  });
  return {
    text: replaced + after,
    cursorPos: replaced.length,
  };
}

export function applyInlineMention(text: string, handle: string, cursorPos?: number): string {
  return applyInlineMentionAtCursor(text, handle, cursorPos).text;
}

export function useAnnotationComposer(
  bots: EffectiveBotProfile[],
  groups: BotGroupDTO[],
  initialNote = '',
  initialCropRect?: NormalizedCropRect | null,
) {
  const hasInitialRegion = Boolean(
    initialCropRect && initialCropRect.width > 0.02 && initialCropRect.height > 0.02,
  );
  const [state, dispatch] = useReducer(annotationComposerReducer, {
    ...initialAnnotationComposerState,
    noteText: initialNote,
    cursorPos: initialNote.length,
    cropMode: hasInitialRegion ? 'region' : 'full',
    cropRect: hasInitialRegion ? (initialCropRect ?? null) : null,
  });

  const mentionCandidates = useMemo(
    () =>
      extractInlineMentionCandidates(
        state.noteText,
        bots,
        groups,
        state.mentionDismissed,
        state.cursorPos,
      ),
    [bots, groups, state.cursorPos, state.mentionDismissed, state.noteText],
  );

  return { state, dispatch, mentionCandidates };
}
