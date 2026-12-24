import {
  Archive,
  Check,
  Code2,
  Columns2,
  FileCode2,
  Link2,
  Loader2,
  Pin,
  Plus,
  Save,
  Search,
  Sparkles,
  StickyNote,
  X,
} from 'lucide-react';
import { CodeMirrorEditor } from '@/features/editor';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { HintTooltip } from '@/shared/ui/tooltip';
import { cn, formatRelativeTime } from '@/shared/lib/utils';
import type { DaemonTransport } from '@/shared/api/http';
import type { NoteDTO } from '@/shared/api/types';
import { useNotesWorkspace } from '../hooks/useNotesWorkspace';
import { MarkdownPreview } from './MarkdownPreview';
import { NotionMarkdownEditor } from './NotionMarkdownEditor';

export interface NotesEditorViewProps {
  transport?: DaemonTransport | null;
  projectId?: string;
  threadId?: string;
  notes: NoteDTO[];
  initialNoteId?: string | null;
  onOpenFile?: (path: string) => void;
  onLocalCreate?: (title: string, content: string) => void;
  onLocalUpdate?: (note: NoteDTO, title: string, content: string) => void;
}

export function NotesEditorView({
  transport,
  projectId,
  threadId,
  notes,
  initialNoteId,
  onOpenFile,
  onLocalCreate,
  onLocalUpdate,
}: NotesEditorViewProps) {
  const {
    state,
    dispatch,
    activeNote,
    filteredNotes,
    noteLinks,
    isSaving,
    isArchiving,
    isAddingLink,
    handleSave,
    handleArchive,
    handleAddLink,
    handleRemoveLink,
  } = useNotesWorkspace({
    transport,
    projectId,
    threadId,
    notes,
    initialNoteId,
    onLocalCreate,
    onLocalUpdate,
  });

  const {
    creating,
    createScope,
    viewMode,
    scopeFilter,
    searchQuery,
    draftTitle,
    draftContent,
    draftPinned,
    dirty,
    linkKind,
    linkTarget,
    linkRelation,
    statusMessage,
  } = state;

  return (
    <div className="flex h-full min-h-0 bg-background">
      {/* Left Notes List Rail */}
      <aside className="flex w-[248px] shrink-0 flex-col border-r border-border bg-panel/60">
        <div className="flex items-center justify-between gap-1.5 border-b border-border px-2.5 py-2">
          <span className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
            <StickyNote className="h-3.5 w-3.5 text-violet-400" />
            <span>Notes ({notes.length})</span>
          </span>
          <HintTooltip label="New Markdown note">
            <Button
              size="sm"
              variant="secondary"
              className="h-6 px-2 text-[10.5px]"
              onClick={() => dispatch({ type: 'start_create', defaultScope: threadId ? 'thread' : 'project' })}
            >
              <Plus className="h-3 w-3" />
              <span>New</span>
            </Button>
          </HintTooltip>
        </div>

        {/* Search + Scope filter */}
        <div className="space-y-1.5 border-b border-border/70 p-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => dispatch({ type: 'set_search_query', query: e.target.value })}
              placeholder="Search notes..."
              className="h-7 pl-6.5 text-[11px]"
            />
          </div>
          <div className="grid grid-cols-3 rounded-md border border-border bg-background/60 p-0.5 text-[10px]">
            {(['all', 'project', 'thread'] as const).map((s) => (
              <button
                key={s}
                type="button"
                onClick={() => dispatch({ type: 'set_scope_filter', scope: s })}
                className={cn(
                  'rounded py-0.5 capitalize cursor-pointer transition-colors',
                  scopeFilter === s ? 'bg-accent text-foreground font-medium' : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {s}
              </button>
            ))}
          </div>
        </div>

        {/* Notes list */}
        <div className="flex-1 overflow-y-auto p-1.5 space-y-1">
          {filteredNotes.length === 0 ? (
            <div className="px-2 py-8 text-center text-[11px] text-muted-foreground">
              No notes match filter
            </div>
          ) : (
            filteredNotes.map((note) => {
              const selected = !creating && activeNote?.ID === note.ID;
              return (
                <button
                  key={note.ID}
                  type="button"
                  onClick={() => dispatch({ type: 'select_note', note })}
                  className={cn(
                    'w-full rounded-md border px-2.5 py-2 text-left transition-colors cursor-pointer space-y-1',
                    selected
                      ? 'border-primary/45 bg-accent/80 text-foreground'
                      : 'border-transparent bg-card/40 text-foreground/85 hover:bg-accent/40',
                  )}
                >
                  <div className="flex items-center justify-between gap-1">
                    <span className="flex items-center gap-1 truncate text-xs font-medium">
                      {note.Pinned && <Pin className="h-3 w-3 shrink-0 text-violet-400" />}
                      <span className="truncate">{note.Title}</span>
                    </span>
                    <Badge variant="outline" className="shrink-0 text-[9px] px-1 py-0">
                      {note.ThreadID ? 'thread' : 'project'}
                    </Badge>
                  </div>
                  <div className="line-clamp-2 text-[10.5px] text-muted-foreground">
                    {note.Content.replace(/[#*`>-]/g, '').trim() || 'Empty note'}
                  </div>
                  <div className="flex items-center justify-between text-[9.5px] font-mono text-muted-foreground/70">
                    <span>v{note.Version}</span>
                    <span>{formatRelativeTime(note.UpdatedAt)}</span>
                  </div>
                </button>
              );
            })
          )}
        </div>
      </aside>

      {/* Right Markdown Editor + Live Preview */}
      <div className="flex min-w-0 flex-1 flex-col">
        {!creating && !activeNote ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 text-center p-8">
            <StickyNote className="h-8 w-8 text-muted-foreground/40" />
            <div className="space-y-1">
              <div className="text-sm font-medium text-foreground">Markdown Notes (Turso + MCP)</div>
              <p className="text-xs text-muted-foreground max-w-sm">
                Create project-wide or thread notes stored in Turso and readable by bots via{' '}
                <code className="font-mono text-violet-300">conduit_notes_read</code>.
              </p>
            </div>
            <Button
              size="sm"
              onClick={() => dispatch({ type: 'start_create', defaultScope: threadId ? 'thread' : 'project' })}
            >
              <Plus className="h-3.5 w-3.5" />
              <span>Create First Note</span>
            </Button>
          </div>
        ) : (
          <>
            {/* Note Toolbar */}
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-panel/50 px-3 py-1.5">
              <div className="flex min-w-0 flex-1 items-center gap-2">
                {viewMode === 'rich' ? (
                  <span className="truncate text-xs font-medium text-foreground/85 max-w-xs">
                    {draftTitle.trim() || 'Untitled Note'}
                  </span>
                ) : (
                  <Input
                    value={draftTitle}
                    onChange={(e) => dispatch({ type: 'set_draft_title', title: e.target.value })}
                    placeholder="Note title..."
                    aria-label="Note title"
                    className="h-7 max-w-sm text-xs font-semibold"
                  />
                )}
                {creating && threadId && (
                  <div className="inline-flex rounded border border-border bg-background/70 p-0.5 text-[10px]">
                    <button
                      type="button"
                      onClick={() => dispatch({ type: 'set_create_scope', scope: 'thread' })}
                      className={cn(
                        'rounded px-1.5 py-0.5 cursor-pointer',
                        createScope === 'thread' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                      )}
                    >
                      Thread
                    </button>
                    <button
                      type="button"
                      onClick={() => dispatch({ type: 'set_create_scope', scope: 'project' })}
                      className={cn(
                        'rounded px-1.5 py-0.5 cursor-pointer',
                        createScope === 'project' ? 'bg-accent text-foreground' : 'text-muted-foreground',
                      )}
                    >
                      Project
                    </button>
                  </div>
                )}
                {!creating && activeNote && (
                  <Badge variant="secondary" className="font-mono text-[10px] shrink-0">
                    {activeNote.ThreadID ? 'Thread' : 'Project'} · v{activeNote.Version}
                  </Badge>
                )}
                {dirty && <span className="h-2 w-2 rounded-full bg-amber-400 shrink-0" />}
                {statusMessage && (
                  <span className="truncate text-[10.5px] text-emerald-300/90">{statusMessage}</span>
                )}
              </div>

              <div className="flex items-center gap-1.5 shrink-0">
                {/* Rich (Notion) / Split / Raw Markdown switcher */}
                <div className="inline-flex rounded border border-border bg-background/70 p-0.5 text-[10.5px]">
                  <HintTooltip label="Rich Notion-style editor">
                    <button
                      type="button"
                      aria-label="Rich editor mode"
                      onClick={() => dispatch({ type: 'set_view_mode', mode: 'rich' })}
                      className={cn(
                        'inline-flex items-center gap-1 rounded px-1.5 py-0.5 cursor-pointer transition-colors',
                        viewMode === 'rich' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <Sparkles className="h-3 w-3" />
                      <span className="hidden sm:inline">Rich</span>
                    </button>
                  </HintTooltip>
                  <HintTooltip label="Split raw Markdown & preview">
                    <button
                      type="button"
                      aria-label="Split mode"
                      onClick={() => dispatch({ type: 'set_view_mode', mode: 'split' })}
                      className={cn(
                        'inline-flex items-center gap-1 rounded px-1.5 py-0.5 cursor-pointer transition-colors',
                        viewMode === 'split' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <Columns2 className="h-3 w-3" />
                      <span className="hidden sm:inline">Split</span>
                    </button>
                  </HintTooltip>
                  <HintTooltip label="Raw Markdown source">
                    <button
                      type="button"
                      aria-label="Raw markdown mode"
                      onClick={() => dispatch({ type: 'set_view_mode', mode: 'raw' })}
                      className={cn(
                        'inline-flex items-center gap-1 rounded px-1.5 py-0.5 cursor-pointer transition-colors',
                        viewMode === 'raw' ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
                      )}
                    >
                      <Code2 className="h-3 w-3" />
                      <span className="hidden sm:inline">Raw</span>
                    </button>
                  </HintTooltip>
                </div>

                <HintTooltip label={draftPinned ? 'Unpin note' : 'Pin note to top'}>
                  <Button
                    size="icon-sm"
                    variant={draftPinned ? 'secondary' : 'ghost'}
                    aria-label="Toggle pin"
                    onClick={() => dispatch({ type: 'toggle_draft_pinned' })}
                  >
                    <Pin className={cn('h-3.5 w-3.5', draftPinned && 'text-violet-400')} />
                  </Button>
                </HintTooltip>

                {!creating && activeNote && transport && (
                  <HintTooltip label="Archive note">
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      disabled={isArchiving}
                      aria-label="Archive note"
                      onClick={() => handleArchive(activeNote)}
                    >
                      <Archive className="h-3.5 w-3.5 text-muted-foreground hover:text-destructive" />
                    </Button>
                  </HintTooltip>
                )}

                <HintTooltip label="Save note to Turso (⌘S)">
                  <Button
                    size="sm"
                    variant={dirty ? 'default' : 'outline'}
                    disabled={isSaving || !draftTitle.trim()}
                    onClick={handleSave}
                    className="h-6 px-2.5 text-[10.5px]"
                  >
                    {isSaving ? (
                      <Loader2 className="h-3 w-3 animate-spin" />
                    ) : !dirty && statusMessage?.toLowerCase().includes('saved') ? (
                      <Check className="h-3 w-3 text-emerald-400" />
                    ) : (
                      <Save className="h-3 w-3" />
                    )}
                    <span>
                      {isSaving
                        ? 'Saving…'
                        : !dirty && statusMessage?.toLowerCase().includes('saved')
                          ? 'Saved'
                          : 'Save'}
                    </span>
                  </Button>
                </HintTooltip>
              </div>
            </div>

            {/* Editor Body (Notion Rich / Split / Raw Markdown) */}
            {viewMode === 'rich' ? (
              <div className="min-h-0 flex-1 overflow-hidden">
                <NotionMarkdownEditor
                  noteKey={creating ? 'new-note' : activeNote?.ID ?? 'empty'}
                  title={draftTitle}
                  onTitleChange={(nextTitle) => dispatch({ type: 'set_draft_title', title: nextTitle })}
                  value={draftContent}
                  onChange={(next) => dispatch({ type: 'set_draft_content', content: next })}
                  onSave={handleSave}
                  onOpenFile={onOpenFile}
                />
              </div>
            ) : (
              <div className="min-h-0 flex-1 grid grid-cols-1 lg:grid-cols-2 divide-x divide-border overflow-hidden">
                <div className={cn('min-h-0 h-full overflow-hidden', viewMode === 'raw' && 'lg:col-span-2')}>
                  <CodeMirrorEditor
                    filePath={activeNote ? `${activeNote.Slug || activeNote.ID}.md` : 'new-note.md'}
                    language="markdown"
                    value={draftContent}
                    wordWrap
                    diagnostics={[]}
                    onChange={(next) => dispatch({ type: 'set_draft_content', content: next })}
                    onSave={handleSave}
                  />
                </div>

                {viewMode === 'split' && (
                  <div className="min-h-0 h-full overflow-y-auto px-5 py-4 bg-background">
                    <MarkdownPreview content={draftContent} onOpenFile={onOpenFile} />
                  </div>
                )}
              </div>
            )}

            {/* Cross-Links Bar (saved notes only) */}
            {!creating && activeNote && (
              <div className="border-t border-border bg-panel/60 px-3 py-2 space-y-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="inline-flex items-center gap-1 text-[10.5px] font-semibold text-muted-foreground mr-1">
                    <Link2 className="h-3 w-3 text-violet-400" />
                    Cross-links ({noteLinks.length})
                  </span>
                  {noteLinks.map((lnk) => (
                    <span
                      key={lnk.ID}
                      className="inline-flex items-center gap-1 rounded-md border border-border bg-card px-2 py-0.5 text-[10.5px]"
                    >
                      {lnk.ToKind === 'file' ? (
                        <button
                          type="button"
                          onClick={() => onOpenFile?.(lnk.ToID)}
                          className="inline-flex items-center gap-1 font-mono text-sky-300 hover:underline cursor-pointer"
                        >
                          <FileCode2 className="h-3 w-3" />
                          <span>{lnk.ToID}</span>
                        </button>
                      ) : (
                        <span className="font-mono text-violet-300">
                          {lnk.ToKind}:{lnk.ToID}
                        </span>
                      )}
                      <span className="text-[9.5px] text-muted-foreground">({lnk.Relation})</span>
                      {transport && (
                        <button
                          type="button"
                          aria-label={`Remove link ${lnk.ToID}`}
                          onClick={() => handleRemoveLink(lnk.ID)}
                          className="text-muted-foreground hover:text-destructive cursor-pointer"
                        >
                          <X className="h-2.5 w-2.5" />
                        </button>
                      )}
                    </span>
                  ))}
                </div>

                {transport && (
                  <form
                    className="flex items-center gap-1.5"
                    onSubmit={(e) => {
                      e.preventDefault();
                      handleAddLink();
                    }}
                  >
                    <Select value={linkKind} onValueChange={(v) => dispatch({ type: 'set_link_kind', kind: v })}>
                      <SelectTrigger className="h-6 w-24 text-[10.5px]">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="file">file</SelectItem>
                        <SelectItem value="thread">thread</SelectItem>
                        <SelectItem value="pr">pr</SelectItem>
                        <SelectItem value="external_story">story</SelectItem>
                        <SelectItem value="memory_record">memory</SelectItem>
                      </SelectContent>
                    </Select>
                    <Input
                      value={linkTarget}
                      onChange={(e) => dispatch({ type: 'set_link_target', target: e.target.value })}
                      placeholder={linkKind === 'file' ? 'e.g. internal/app/chat/service.go' : 'Target entity ID...'}
                      className="h-6 flex-1 font-mono text-[11px]"
                    />
                    <Select value={linkRelation} onValueChange={(v) => dispatch({ type: 'set_link_relation', relation: v })}>
                      <SelectTrigger className="h-6 w-28 text-[10.5px]">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="documents">documents</SelectItem>
                        <SelectItem value="references">references</SelectItem>
                        <SelectItem value="implements">implements</SelectItem>
                        <SelectItem value="tracks">tracks</SelectItem>
                        <SelectItem value="verifies">verifies</SelectItem>
                      </SelectContent>
                    </Select>
                    <Button
                      type="submit"
                      size="sm"
                      variant="secondary"
                      disabled={isAddingLink || !linkTarget.trim()}
                      className="h-6 px-2 text-[10.5px]"
                    >
                      Link
                    </Button>
                  </form>
                )}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}
