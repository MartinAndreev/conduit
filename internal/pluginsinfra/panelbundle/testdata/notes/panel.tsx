import { Button, definePanel, Field, host, Input, Stack, Table, useEffect, useState } from '@conduit/plugin';
import { emptyText } from './lib/text';

interface Note {
  id: string;
  title: string;
}

function App() {
  const [notes, setNotes] = useState<Note[]>([]);
  const [title, setTitle] = useState('');

  useEffect(() => {
    host.storage.get<Note[]>('notes').then((saved) => setNotes(saved ?? []));
  }, []);

  async function add() {
    const next = [...notes, { id: String(notes.length + 1), title }];
    setNotes(next);
    setTitle('');
    await host.storage.set('notes', next);
  }

  return (
    <Stack gap="md">
      <Table
        columns={[{ id: 'title', header: 'Title' }]}
        rows={notes.map((note) => ({ id: note.id, cells: { title: note.title } }))}
        empty={emptyText}
      />
      <Field label="Title">
        <Input value={title} onChange={setTitle} onSubmit={add} />
      </Field>
      <Button tone="primary" disabled={title === ''} onClick={add}>
        Add
      </Button>
    </Stack>
  );
}

definePanel(App);
