import { useMemo, useReducer } from 'react';

export type NotionSlashCommandId =
  | 'heading1'
  | 'heading2'
  | 'heading3'
  | 'bulletList'
  | 'orderedList'
  | 'taskList'
  | 'codeBlock'
  | 'blockquote'
  | 'horizontalRule'
  | 'fileLink';

export interface NotionSlashCommandDef {
  id: NotionSlashCommandId;
  title: string;
  description: string;
  shortcut: string;
  keywords: string[];
}

export const NOTION_SLASH_COMMANDS: NotionSlashCommandDef[] = [
  {
    id: 'heading1',
    title: 'Heading 1',
    description: 'Big section heading',
    shortcut: '#',
    keywords: ['h1', 'heading', 'title', 'header'],
  },
  {
    id: 'heading2',
    title: 'Heading 2',
    description: 'Medium section heading',
    shortcut: '##',
    keywords: ['h2', 'heading', 'subtitle', 'section'],
  },
  {
    id: 'heading3',
    title: 'Heading 3',
    description: 'Small subsection heading',
    shortcut: '###',
    keywords: ['h3', 'heading', 'sub'],
  },
  {
    id: 'taskList',
    title: 'To-do checklist',
    description: 'Track tasks with clickable checkboxes',
    shortcut: '[]',
    keywords: ['todo', 'task', 'check', 'checkbox', 'list'],
  },
  {
    id: 'bulletList',
    title: 'Bullet list',
    description: 'Create a simple bulleted list',
    shortcut: '-',
    keywords: ['ul', 'bullet', 'list', 'unordered'],
  },
  {
    id: 'orderedList',
    title: 'Numbered list',
    description: 'Create an ordered list',
    shortcut: '1.',
    keywords: ['ol', 'number', 'ordered', 'list'],
  },
  {
    id: 'codeBlock',
    title: 'Code block',
    description: 'Syntax-highlighted code snippet',
    shortcut: '```',
    keywords: ['code', 'snippet', 'pre', 'fence'],
  },
  {
    id: 'blockquote',
    title: 'Quote / Callout',
    description: 'Highlight an insight or decision',
    shortcut: '>',
    keywords: ['quote', 'callout', 'blockquote', 'note'],
  },
  {
    id: 'horizontalRule',
    title: 'Divider',
    description: 'Visually divide blocks with a line',
    shortcut: '---',
    keywords: ['hr', 'divider', 'line', 'separator'],
  },
  {
    id: 'fileLink',
    title: 'File reference',
    description: 'Insert a clickable [[file:path]] link',
    shortcut: '[[file:]]',
    keywords: ['file', 'link', 'ref', 'path', 'crosslink'],
  },
];

export interface NotionEditorUIState {
  slashOpen: boolean;
  slashQuery: string;
  slashRangeFrom: number | null;
  slashCoords: { top: number; left: number } | null;
  selectedIndex: number;
  linkPopoverOpen: boolean;
  linkDraft: string;
}

export type NotionEditorUIAction =
  | { type: 'open_slash'; query: string; rangeFrom: number; coords: { top: number; left: number } }
  | { type: 'close_slash' }
  | { type: 'move_selection'; delta: number; max: number }
  | { type: 'set_selected_index'; index: number }
  | { type: 'open_link_popover'; initialUrl: string }
  | { type: 'set_link_draft'; url: string }
  | { type: 'close_link_popover' };

export const initialNotionEditorUIState: NotionEditorUIState = {
  slashOpen: false,
  slashQuery: '',
  slashRangeFrom: null,
  slashCoords: null,
  selectedIndex: 0,
  linkPopoverOpen: false,
  linkDraft: '',
};

export function filterSlashCommands(query: string): NotionSlashCommandDef[] {
  const q = query.trim().toLowerCase();
  if (!q) return NOTION_SLASH_COMMANDS;
  return NOTION_SLASH_COMMANDS.filter(
    (item) =>
      item.title.toLowerCase().includes(q) ||
      item.description.toLowerCase().includes(q) ||
      item.keywords.some((kw) => kw.includes(q)),
  );
}

export function notionEditorUIReducer(
  state: NotionEditorUIState,
  action: NotionEditorUIAction,
): NotionEditorUIState {
  switch (action.type) {
    case 'open_slash': {
      const resetIndex = state.slashQuery !== action.query || !state.slashOpen;
      return {
        ...state,
        slashOpen: true,
        slashQuery: action.query,
        slashRangeFrom: action.rangeFrom,
        slashCoords: action.coords,
        selectedIndex: resetIndex ? 0 : state.selectedIndex,
      };
    }
    case 'close_slash':
      if (!state.slashOpen) return state;
      return {
        ...state,
        slashOpen: false,
        slashQuery: '',
        slashRangeFrom: null,
        slashCoords: null,
        selectedIndex: 0,
      };
    case 'move_selection': {
      if (action.max <= 0) return { ...state, selectedIndex: 0 };
      const next = (state.selectedIndex + action.delta + action.max) % action.max;
      return { ...state, selectedIndex: next };
    }
    case 'set_selected_index':
      return { ...state, selectedIndex: action.index };
    case 'open_link_popover':
      return { ...state, linkPopoverOpen: true, linkDraft: action.initialUrl };
    case 'set_link_draft':
      return { ...state, linkDraft: action.url };
    case 'close_link_popover':
      return { ...state, linkPopoverOpen: false, linkDraft: '' };
    default:
      return state;
  }
}

export function useNotionEditorUI() {
  const [state, dispatch] = useReducer(notionEditorUIReducer, initialNotionEditorUIState);
  const filteredCommands = useMemo(() => filterSlashCommands(state.slashQuery), [state.slashQuery]);
  return { state, dispatch, filteredCommands };
}
