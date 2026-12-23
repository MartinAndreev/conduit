import { useCallback, useEffect, useRef } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import { BubbleMenu } from '@tiptap/react/menus';
import StarterKit from '@tiptap/starter-kit';
import Placeholder from '@tiptap/extension-placeholder';
import TaskList from '@tiptap/extension-task-list';
import TaskItem from '@tiptap/extension-task-item';
import Link from '@tiptap/extension-link';
import Typography from '@tiptap/extension-typography';
import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight';
import { Markdown } from '@tiptap/markdown';
import { common, createLowlight } from 'lowlight';
import {
  Bold,
  Check,
  CheckSquare,
  Code,
  Code2,
  FileCode2,
  Heading1,
  Heading2,
  Heading3,
  Italic,
  Link2,
  List,
  ListOrdered,
  Minus,
  Quote,
  Redo2,
  Strikethrough,
  Undo2,
  Unlink,
  X,
} from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { HintTooltip } from '@/shared/ui/tooltip';
import { openExternalURL } from '@/shared/lib/openExternal';
import { cn } from '@/shared/lib/utils';
import {
  useNotionEditorUI,
  type NotionSlashCommandDef,
  type NotionSlashCommandId,
} from '../hooks/useNotionSlashMenu';

const lowlight = createLowlight(common);

export interface NotionMarkdownEditorProps {
  /** Stable identifier for the current note (e.g., note.ID or 'new-note'). */
  noteKey: string;
  /** Markdown document content. */
  value: string;
  /** Editable document title rendered Notion-style at the top of the canvas. */
  title?: string;
  onTitleChange?: (title: string) => void;
  onChange: (markdown: string) => void;
  onSave?: () => void;
  onOpenFile?: (path: string) => void;
  placeholder?: string;
  className?: string;
}

const SLASH_ICONS: Record<NotionSlashCommandId, typeof Heading1> = {
  heading1: Heading1,
  heading2: Heading2,
  heading3: Heading3,
  taskList: CheckSquare,
  bulletList: List,
  orderedList: ListOrdered,
  codeBlock: Code2,
  blockquote: Quote,
  horizontalRule: Minus,
  fileLink: FileCode2,
};

export function NotionMarkdownEditor({
  noteKey,
  value,
  title,
  onTitleChange,
  onChange,
  onSave,
  onOpenFile,
  placeholder = 'Type "/" for commands, or write Markdown (# Heading, - list, [] checklist)...',
  className,
}: NotionMarkdownEditorProps) {
  const { state, dispatch, filteredCommands } = useNotionEditorUI();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const slashMenuRef = useRef<HTMLDivElement | null>(null);
  const lastEmittedRef = useRef<string>(value);
  const lastNoteKeyRef = useRef<string>(noteKey);
  const onChangeRef = useRef(onChange);
  const onSaveRef = useRef(onSave);
  const slashStateRef = useRef(state);
  const filteredRef = useRef(filteredCommands);

  onChangeRef.current = onChange;
  onSaveRef.current = onSave;
  slashStateRef.current = state;
  filteredRef.current = filteredCommands;

  const editor = useEditor({
    extensions: [
      StarterKit.configure({
        codeBlock: false,
      }),
      CodeBlockLowlight.configure({
        lowlight,
      }),
      TaskList,
      TaskItem.configure({
        nested: true,
      }),
      Link.configure({
        openOnClick: false,
        autolink: true,
        HTMLAttributes: {
          rel: 'noopener noreferrer',
        },
      }),
      Typography,
      Placeholder.configure({
        placeholder,
        emptyEditorClass: 'is-editor-empty',
        emptyNodeClass: 'is-empty',
      }),
      Markdown.configure({
        markedOptions: {
          gfm: true,
          breaks: false,
        },
      }),
    ],
    content: value,
    contentType: 'markdown',
    editorProps: {
      attributes: {
        class: 'conduit-tiptap',
        'aria-label': 'Markdown document editor',
      },
      handleClick(_view, _pos, event) {
        const target = event.target as HTMLElement | null;
        const anchor = target?.closest('a') as HTMLAnchorElement | null;
        if (anchor?.href) {
          event.preventDefault();
          openExternalURL(anchor.href);
          return true;
        }
        return false;
      },
      handleKeyDown(view, event) {
        if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
          event.preventDefault();
          onSaveRef.current?.();
          return true;
        }
        const st = slashStateRef.current;
        const items = filteredRef.current;
        if (st.slashOpen) {
          if (event.key === 'ArrowDown') {
            event.preventDefault();
            dispatch({ type: 'move_selection', delta: 1, max: items.length });
            return true;
          }
          if (event.key === 'ArrowUp') {
            event.preventDefault();
            dispatch({ type: 'move_selection', delta: -1, max: items.length });
            return true;
          }
          if (event.key === 'Escape') {
            event.preventDefault();
            dispatch({ type: 'close_slash' });
            return true;
          }
          if ((event.key === 'Enter' || event.key === 'Tab') && items.length > 0) {
            event.preventDefault();
            const picked = items[st.selectedIndex] ?? items[0];
            if (picked) {
              executeSlashCommandRef.current(picked.id);
            }
            return true;
          }
        }
        // Check if user clicks/presses Ctrl+Click on [[file:...]] text
        void view;
        return false;
      },
    },
    onUpdate({ editor: ed }) {
      const md = ed.getMarkdown();
      if (md !== lastEmittedRef.current) {
        lastEmittedRef.current = md;
        onChangeRef.current(md);
      }

      // Detect Notion `/` slash trigger in current textblock (outside code blocks)
      const { selection } = ed.state;
      if (!selection.empty || ed.isActive('codeBlock')) {
        dispatch({ type: 'close_slash' });
        return;
      }
      const { $from } = selection;
      const textBefore = $from.parent.textBetween(0, $from.parentOffset, '\uFFFC', '\uFFFC');
      const match = /(?:^|\s)\/([a-zA-Z0-9_-]*)$/.exec(textBefore);
      if (match && containerRef.current) {
        const query = match[1] ?? '';
        const slashOffset = textBefore.length - query.length - 1;
        const rangeFrom = $from.start() + slashOffset;
        try {
          const caretCoords = ed.view.coordsAtPos(selection.from);
          const containerRect = containerRef.current.getBoundingClientRect();
          const top = caretCoords.bottom - containerRect.top + containerRef.current.scrollTop + 6;
          const left = Math.max(
            12,
            Math.min(caretCoords.left - containerRect.left, containerRect.width - 280),
          );
          dispatch({ type: 'open_slash', query, rangeFrom, coords: { top, left } });
        } catch {
          dispatch({ type: 'close_slash' });
        }
      } else {
        dispatch({ type: 'close_slash' });
      }
    },
    onSelectionUpdate({ editor: ed }) {
      if (!ed.state.selection.empty) {
        dispatch({ type: 'close_slash' });
      }
    },
  });

  const executeSlashCommand = useCallback(
    (cmdId: NotionSlashCommandId) => {
      if (!editor) return;
      const rangeFrom = slashStateRef.current.slashRangeFrom;
      const rangeTo = editor.state.selection.from;
      const chain = editor.chain().focus();
      if (rangeFrom !== null && rangeFrom <= rangeTo) {
        chain.deleteRange({ from: rangeFrom, to: rangeTo });
      }
      switch (cmdId) {
        case 'heading1':
          chain.setHeading({ level: 1 }).run();
          break;
        case 'heading2':
          chain.setHeading({ level: 2 }).run();
          break;
        case 'heading3':
          chain.setHeading({ level: 3 }).run();
          break;
        case 'taskList':
          chain.toggleTaskList().run();
          break;
        case 'bulletList':
          chain.toggleBulletList().run();
          break;
        case 'orderedList':
          chain.toggleOrderedList().run();
          break;
        case 'codeBlock':
          chain.toggleCodeBlock().run();
          break;
        case 'blockquote':
          chain.toggleBlockquote().run();
          break;
        case 'horizontalRule':
          chain.setHorizontalRule().run();
          break;
        case 'fileLink':
          chain.insertContent('[[file:path/to/file.go]]').run();
          break;
      }
      dispatch({ type: 'close_slash' });
    },
    [dispatch, editor],
  );

  const executeSlashCommandRef = useRef(executeSlashCommand);
  executeSlashCommandRef.current = executeSlashCommand;

  // Sync external Markdown content changes (switching notes or returning from Raw mode)
  useEffect(() => {
    if (!editor) return;
    const noteChanged = lastNoteKeyRef.current !== noteKey;
    if (noteChanged || value !== lastEmittedRef.current) {
      lastNoteKeyRef.current = noteKey;
      lastEmittedRef.current = value;
      editor.commands.setContent(value, { contentType: 'markdown', emitUpdate: false });
      dispatch({ type: 'close_slash' });
    }
  }, [dispatch, editor, noteKey, value]);

  // Close slash popover on outside pointerdown
  useEffect(() => {
    if (!state.slashOpen) return;
    const onPointerDown = (e: PointerEvent) => {
      if (slashMenuRef.current && !slashMenuRef.current.contains(e.target as Node)) {
        dispatch({ type: 'close_slash' });
      }
    };
    window.addEventListener('pointerdown', onPointerDown);
    return () => window.removeEventListener('pointerdown', onPointerDown);
  }, [dispatch, state.slashOpen]);

  // Keep active slash menu item scrolled into view on keyboard navigation
  useEffect(() => {
    if (!state.slashOpen || !slashMenuRef.current) return;
    const activeEl = slashMenuRef.current.querySelector<HTMLElement>('[data-selected="true"]');
    activeEl?.scrollIntoView({ block: 'nearest' });
  }, [state.selectedIndex, state.slashOpen]);

  const applyLink = () => {
    if (!editor) return;
    const url = state.linkDraft.trim();
    if (!url) {
      editor.chain().focus().extendMarkRange('link').unsetLink().run();
    } else {
      const normalized = /^https?:\/\/|^mailto:/i.test(url) ? url : `https://${url}`;
      editor.chain().focus().extendMarkRange('link').setLink({ href: normalized }).run();
    }
    dispatch({ type: 'close_link_popover' });
  };

  if (!editor) {
    return null;
  }

  return (
    <div className={cn('flex h-full min-h-0 flex-col bg-background', className)}>
      {/* Compact Notion-style Formatting Bar */}
      <div className="flex flex-wrap items-center justify-between gap-1 border-b border-border/70 bg-panel/35 px-3 py-1 select-none">
        <div className="flex flex-wrap items-center gap-0.5">
          <ToolbarIconButton
            label="Heading 1 (# )"
            active={editor.isActive('heading', { level: 1 })}
            onClick={() => editor.chain().focus().toggleHeading({ level: 1 }).run()}
          >
            <Heading1 className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Heading 2 (## )"
            active={editor.isActive('heading', { level: 2 })}
            onClick={() => editor.chain().focus().toggleHeading({ level: 2 }).run()}
          >
            <Heading2 className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Heading 3 (### )"
            active={editor.isActive('heading', { level: 3 })}
            onClick={() => editor.chain().focus().toggleHeading({ level: 3 }).run()}
          >
            <Heading3 className="h-3.5 w-3.5" />
          </ToolbarIconButton>

          <span className="mx-1 h-3.5 w-px bg-border" />

          <ToolbarIconButton
            label="Bold (⌘B)"
            active={editor.isActive('bold')}
            onClick={() => editor.chain().focus().toggleBold().run()}
          >
            <Bold className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Italic (⌘I)"
            active={editor.isActive('italic')}
            onClick={() => editor.chain().focus().toggleItalic().run()}
          >
            <Italic className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Strikethrough"
            active={editor.isActive('strike')}
            onClick={() => editor.chain().focus().toggleStrike().run()}
          >
            <Strikethrough className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Inline code (`code`)"
            active={editor.isActive('code')}
            onClick={() => editor.chain().focus().toggleCode().run()}
          >
            <Code className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Insert / edit link"
            active={editor.isActive('link') || state.linkPopoverOpen}
            onClick={() =>
              dispatch({
                type: 'open_link_popover',
                initialUrl: (editor.getAttributes('link').href as string | undefined) ?? '',
              })
            }
          >
            <Link2 className="h-3.5 w-3.5" />
          </ToolbarIconButton>

          <span className="mx-1 h-3.5 w-px bg-border" />

          <ToolbarIconButton
            label="To-do checklist ([] )"
            active={editor.isActive('taskList')}
            onClick={() => editor.chain().focus().toggleTaskList().run()}
          >
            <CheckSquare className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Bullet list (- )"
            active={editor.isActive('bulletList')}
            onClick={() => editor.chain().focus().toggleBulletList().run()}
          >
            <List className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Numbered list (1. )"
            active={editor.isActive('orderedList')}
            onClick={() => editor.chain().focus().toggleOrderedList().run()}
          >
            <ListOrdered className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Quote / callout (> )"
            active={editor.isActive('blockquote')}
            onClick={() => editor.chain().focus().toggleBlockquote().run()}
          >
            <Quote className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Code block (```)"
            active={editor.isActive('codeBlock')}
            onClick={() => editor.chain().focus().toggleCodeBlock().run()}
          >
            <Code2 className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Divider (---)"
            active={false}
            onClick={() => editor.chain().focus().setHorizontalRule().run()}
          >
            <Minus className="h-3.5 w-3.5" />
          </ToolbarIconButton>

          <span className="mx-1 h-3.5 w-px bg-border" />

          <ToolbarIconButton
            label="Undo (⌘Z)"
            active={false}
            disabled={!editor.can().undo()}
            onClick={() => editor.chain().focus().undo().run()}
          >
            <Undo2 className="h-3.5 w-3.5" />
          </ToolbarIconButton>
          <ToolbarIconButton
            label="Redo (⇧⌘Z)"
            active={false}
            disabled={!editor.can().redo()}
            onClick={() => editor.chain().focus().redo().run()}
          >
            <Redo2 className="h-3.5 w-3.5" />
          </ToolbarIconButton>
        </div>

        <span className="hidden md:inline text-[10px] text-muted-foreground/75 font-mono">
          Type <kbd className="rounded border border-border bg-card px-1 py-0.25 text-foreground/80">/</kbd> for blocks
        </span>
      </div>

      {/* Inline Link Editor Bar (no browser window.prompt) */}
      {state.linkPopoverOpen && (
        <form
          className="flex items-center gap-1.5 border-b border-primary/30 bg-card/90 px-3 py-1.5"
          onSubmit={(e) => {
            e.preventDefault();
            applyLink();
          }}
        >
          <Link2 className="h-3.5 w-3.5 text-violet-400 shrink-0" />
          <Input
            autoFocus
            value={state.linkDraft}
            onChange={(e) => dispatch({ type: 'set_link_draft', url: e.target.value })}
            placeholder="https://example.com/spec"
            aria-label="Link URL"
            className="h-6 max-w-md font-mono text-[11px]"
          />
          <Button type="submit" size="sm" className="h-6 px-2 text-[10.5px]">
            <Check className="h-3 w-3" />
            <span>Apply</span>
          </Button>
          {editor.isActive('link') && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-6 px-2 text-[10.5px] text-rose-300"
              onClick={() => {
                editor.chain().focus().extendMarkRange('link').unsetLink().run();
                dispatch({ type: 'close_link_popover' });
              }}
            >
              <Unlink className="h-3 w-3" />
              <span>Remove</span>
            </Button>
          )}
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label="Cancel link"
            onClick={() => dispatch({ type: 'close_link_popover' })}
          >
            <X className="h-3 w-3" />
          </Button>
        </form>
      )}

      {/* Notion-like Document Canvas */}
      <div ref={containerRef} className="relative min-h-0 flex-1 overflow-y-auto px-6 py-5 sm:px-10">
        <div className="mx-auto max-w-3xl">
          {/* Borderless Notion Document Title */}
          {onTitleChange && (
            <input
              type="text"
              value={title ?? ''}
              onChange={(e) => onTitleChange(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  editor.commands.focus('start');
                } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
                  e.preventDefault();
                  onSave?.();
                }
              }}
              placeholder="Untitled Note"
              aria-label="Document title"
              className="mb-3 w-full bg-transparent text-2xl font-bold tracking-tight text-foreground placeholder:text-muted-foreground/40 focus:outline-none"
            />
          )}

          {/* Selection Floating Bubble Menu */}
          <BubbleMenu
            editor={editor}
            className="flex items-center gap-0.5 rounded-lg border border-border bg-popover/95 px-1 py-0.5 shadow-xl backdrop-blur"
          >
            <BubbleButton
              label="Bold"
              active={editor.isActive('bold')}
              onClick={() => editor.chain().focus().toggleBold().run()}
            >
              <Bold className="h-3 w-3" />
            </BubbleButton>
            <BubbleButton
              label="Italic"
              active={editor.isActive('italic')}
              onClick={() => editor.chain().focus().toggleItalic().run()}
            >
              <Italic className="h-3 w-3" />
            </BubbleButton>
            <BubbleButton
              label="Strikethrough"
              active={editor.isActive('strike')}
              onClick={() => editor.chain().focus().toggleStrike().run()}
            >
              <Strikethrough className="h-3 w-3" />
            </BubbleButton>
            <BubbleButton
              label="Code"
              active={editor.isActive('code')}
              onClick={() => editor.chain().focus().toggleCode().run()}
            >
              <Code className="h-3 w-3" />
            </BubbleButton>
            <span className="mx-0.5 h-3 w-px bg-border" />
            <BubbleButton
              label="H1"
              active={editor.isActive('heading', { level: 1 })}
              onClick={() => editor.chain().focus().toggleHeading({ level: 1 }).run()}
            >
              <Heading1 className="h-3 w-3" />
            </BubbleButton>
            <BubbleButton
              label="H2"
              active={editor.isActive('heading', { level: 2 })}
              onClick={() => editor.chain().focus().toggleHeading({ level: 2 }).run()}
            >
              <Heading2 className="h-3 w-3" />
            </BubbleButton>
            <BubbleButton
              label="Link"
              active={editor.isActive('link')}
              onClick={() =>
                dispatch({
                  type: 'open_link_popover',
                  initialUrl: (editor.getAttributes('link').href as string | undefined) ?? '',
                })
              }
            >
              <Link2 className="h-3 w-3" />
            </BubbleButton>
          </BubbleMenu>

          <EditorContent editor={editor} />

          {/* Quick clickable [[file:...]] references extracted from the current document */}
          {onOpenFile && <DetectedFileReferences markdown={value} onOpenFile={onOpenFile} />}
        </div>

        {/* Notion `/` Slash Command Popover */}
        {state.slashOpen && state.slashCoords && (
          <div
            ref={slashMenuRef}
            role="listbox"
            aria-label="Insert block"
            style={{ top: state.slashCoords.top, left: state.slashCoords.left }}
            className="absolute z-50 w-64 max-h-72 overflow-y-auto rounded-lg border border-border bg-popover/98 shadow-2xl backdrop-blur"
          >
            <div className="sticky top-0 z-10 flex items-center justify-between border-b border-border/70 bg-popover px-2.5 py-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
              <span>Basic blocks</span>
              <span className="font-mono font-normal">↑↓ · enter · esc</span>
            </div>
            {filteredCommands.length === 0 ? (
              <div className="px-3 py-3 text-[11px] text-muted-foreground">
                No matching blocks for &ldquo;/{state.slashQuery}&rdquo;
              </div>
            ) : (
              <div className="p-1 space-y-0.5">
                {filteredCommands.map((cmd: NotionSlashCommandDef, idx: number) => {
                  const Icon = SLASH_ICONS[cmd.id];
                  const selected = idx === state.selectedIndex;
                  return (
                    <button
                      key={cmd.id}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      data-selected={selected ? 'true' : undefined}
                      onMouseEnter={() => dispatch({ type: 'set_selected_index', index: idx })}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        executeSlashCommand(cmd.id);
                      }}
                      className={cn(
                        'flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                        selected ? 'bg-accent text-foreground' : 'text-foreground/85 hover:bg-accent/50',
                      )}
                    >
                      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-border/80 bg-card text-violet-300">
                        <Icon className="h-3.5 w-3.5" />
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="text-[11.5px] font-medium leading-tight">{cmd.title}</div>
                        <div className="truncate text-[10px] text-muted-foreground">{cmd.description}</div>
                      </div>
                      <span className="shrink-0 rounded border border-border/70 bg-background/70 px-1 py-0.5 font-mono text-[9.5px] text-muted-foreground">
                        {cmd.shortcut}
                      </span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

function ToolbarIconButton({
  label,
  active,
  disabled,
  onClick,
  children,
}: {
  label: string;
  active: boolean;
  disabled?: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <HintTooltip label={label}>
      <button
        type="button"
        disabled={disabled}
        aria-label={label}
        aria-pressed={active}
        onClick={onClick}
        className={cn(
          'flex h-6 w-6 items-center justify-center rounded transition-colors cursor-pointer disabled:opacity-35 disabled:cursor-not-allowed',
          active
            ? 'bg-primary/20 text-violet-200 ring-1 ring-primary/40'
            : 'text-muted-foreground hover:bg-accent hover:text-foreground',
        )}
      >
        {children}
      </button>
    </HintTooltip>
  );
}

function BubbleButton({
  label,
  active,
  onClick,
  children,
}: {
  label: string;
  active: boolean;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      aria-pressed={active}
      onMouseDown={(e) => {
        e.preventDefault();
        onClick();
      }}
      className={cn(
        'flex h-6 w-6 items-center justify-center rounded transition-colors cursor-pointer',
        active
          ? 'bg-primary/25 text-violet-200'
          : 'text-muted-foreground hover:bg-accent hover:text-foreground',
      )}
    >
      {children}
    </button>
  );
}

function DetectedFileReferences({
  markdown,
  onOpenFile,
}: {
  markdown: string;
  onOpenFile: (path: string) => void;
}) {
  const matches = Array.from(markdown.matchAll(/\[\[file:([^\]]+)\]\]/g))
    .map((m) => m[1].trim())
    .filter((p) => p && p !== 'path/to/file.go');
  const unique = Array.from(new Set(matches));
  if (unique.length === 0) return null;

  return (
    <div className="mt-6 flex flex-wrap items-center gap-1.5 border-t border-border/50 pt-3">
      <span className="text-[10px] font-medium text-muted-foreground">Referenced files:</span>
      {unique.map((path) => (
        <button
          key={path}
          type="button"
          onClick={() => onOpenFile(path)}
          className="inline-flex items-center gap-1 rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 font-mono text-[10.5px] text-sky-300 hover:bg-sky-500/20 cursor-pointer"
        >
          <FileCode2 className="h-3 w-3" />
          <span>{path}</span>
        </button>
      ))}
    </div>
  );
}
