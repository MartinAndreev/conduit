import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import type { Locale } from '@/shared/api/types';
import { createDataTableColumnHelper, DataTable } from './data-table';
import type { CellEditorSpec } from './data-table-editing';

interface Person {
  id: string;
  name: string | null;
  notes: string;
  salary: string;
  active: string;
  role: string;
  joined: string;
  settings: string | null;
}

const helper = createDataTableColumnHelper<Person>();
const shown = (value: string | null) =>
  value === null ? (
    <span className="rounded border border-dashed border-muted-foreground/40 px-1 font-mono text-[10px] italic text-muted-foreground">
      NULL
    </span>
  ) : (
    value
  );

const FIELDS = ['name', 'notes', 'salary', 'active', 'role', 'joined', 'settings'] as const;
const columns = helper.columns(
  FIELDS.map((field) =>
    helper.accessor(field, {
      header: field,
      size: field === 'joined' ? 260 : 140,
      cell: (cell) => <span className="block truncate">{shown(cell.getValue() as string | null)}</span>,
    }),
  ),
);

const EDITORS: Record<string, CellEditorSpec> = {
  name: { type: 'text', nullable: true },
  notes: { type: 'multiline' },
  salary: { type: 'number', nullable: true },
  active: { type: 'boolean', nullable: true },
  role: {
    type: 'select',
    options: [
      { value: 'admin', label: 'Administrator' },
      { value: 'editor', label: 'Editor' },
      { value: 'user', label: 'User' },
    ],
  },
  joined: { type: 'datetime' },
  settings: { type: 'json', nullable: true },
};

const person = (index: number): Person => ({
  id: String(index),
  name: index === 2 ? null : index === 3 ? '' : `Person ${index}`,
  notes: 'Likes short meetings.',
  salary: index === 1 ? '9007199254740993' : `${4000 + index}.10`,
  active: index % 2 ? 'true' : 'false',
  role: 'user',
  joined: '2026-12-30 10:15:00.123456+02:00',
  settings: index === 2 ? null : '{\n  "theme": "dark",\n  "size": 12\n}',
});

function People({ rows = 6, virtual, locale = 'en' }: { rows?: number; virtual?: boolean; locale?: Locale }) {
  const [people, setPeople] = useState(() => Array.from({ length: rows }, (_, i) => person(i + 1)));
  return (
    <div className={virtual ? 'h-96 p-4' : 'p-4 pb-72'}>
      <DataTable
        data={people}
        columns={columns}
        getRowId={(row) => row.id}
        virtual={virtual}
        editing={{
          locale,
          editor: (column) => ({ ...EDITORS[column], label: column }),
          cell: (row, column) => ({
            value: row[column as keyof Person],
            locked: row.id === '4',
            loading: row.id === '5' && column === 'notes',
          }),
          onEdit: (id, column, value) =>
            setPeople((before) => before.map((item) => (item.id === id ? { ...item, [column]: value } : item))),
        }}
      />
    </div>
  );
}

const meta: Meta<typeof People> = { title: 'UI Kit / Data / Editable table', component: People };
export default meta;

export const Short: StoryObj<typeof People> = {};
export const ThousandsOfRows: StoryObj<typeof People> = { args: { rows: 5000, virtual: true } };
export const Bulgarian: StoryObj<typeof People> = { args: { locale: 'bg' } };
