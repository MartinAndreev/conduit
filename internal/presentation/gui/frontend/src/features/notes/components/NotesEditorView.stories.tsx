import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { mockNotes } from '@/shared/test/mock-data';
import { NotesEditorView } from './NotesEditorView';
import { NotionMarkdownEditor } from './NotionMarkdownEditor';

const meta: Meta<typeof NotesEditorView> = {
  title: 'Features / Notes / NotesEditorView',
  component: NotesEditorView,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof NotesEditorView>;

export const NotionRichWorkspace: Story = {
  render: () => {
    const [notes, setNotes] = useState(mockNotes);
    return (
      <div className="h-[600px] border border-border rounded-lg overflow-hidden">
        <NotesEditorView
          projectId="proj_conduit"
          threadId="thr_con9"
          notes={notes}
          onLocalCreate={(title, content) =>
            setNotes((prev) => [
              {
                ID: `note_${Date.now()}`,
                ProjectID: 'proj_conduit',
                ThreadID: 'thr_con9',
                Slug: title.toLowerCase().replace(/\s+/g, '-'),
                Title: title,
                Content: content,
                Pinned: false,
                Version: 1,
                UpdatedAt: new Date().toISOString(),
              },
              ...prev,
            ])
          }
          onLocalUpdate={(note, title, content) =>
            setNotes((prev) =>
              prev.map((n) => (n.ID === note.ID ? { ...n, Title: title, Content: content, Version: n.Version + 1 } : n)),
            )
          }
        />
      </div>
    );
  },
};

export const StandaloneNotionCanvas: Story = {
  render: () => {
    const [title, setTitle] = useState('Architecture Decisions (CON-12)');
    const [md, setMd] = useState(
      [
        '## Turso Notes & MCP Round-trip',
        '',
        'Notes are stored as pure **Markdown** in Turso so both humans and bots (`conduit_notes_read`) share the exact same document.',
        '',
        '- [x] TipTap v3 Notion-style rich editor',
        '- [x] `/` slash command block palette',
        '- [ ] Add keyboard shortcuts cheatsheet',
        '',
        '> Tip: Select any text to open the floating BubbleMenu, or type `/` on a new line.',
        '',
        '```go',
        'func (h *NotesController) Update(w http.ResponseWriter, r *http.Request) {',
        '    // Persists directly to Turso + broadcasts workbench.notes_updated',
        '}',
        '```',
        '',
        'See [[file:internal/daemon/httpapi/notes_controller.go]] for the HTTP routes.',
      ].join('\n'),
    );
    return (
      <div className="h-[560px] border border-border rounded-lg overflow-hidden">
        <NotionMarkdownEditor
          noteKey="story-standalone"
          title={title}
          onTitleChange={setTitle}
          value={md}
          onChange={setMd}
        />
      </div>
    );
  },
};
