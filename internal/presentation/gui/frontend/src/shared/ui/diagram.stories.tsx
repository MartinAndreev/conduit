import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Diagram, type DiagramLink, type DiagramTable } from './diagram';

const id = { name: 'id', type: 'bigint', key: 'primary' as const };
const ref = (name: string) => ({ name, type: 'bigint', key: 'foreign' as const });

function shop(): { tables: DiagramTable[]; links: DiagramLink[] } {
  return {
    tables: [
      { id: 'orders', title: 'orders', group: 'shop', fields: [id, ref('customer_id'), { name: 'total', type: 'numeric' }, { name: 'created_at', type: 'timestamptz' }] },
      { id: 'customers', title: 'customers', group: 'shop', fields: [id, { name: 'email', type: 'text' }, { name: 'name', type: 'text' }] },
      { id: 'lines', title: 'order_lines', group: 'shop', fields: [id, ref('order_id'), { name: 'quantity', type: 'int' }] },
    ],
    links: [
      { from: { table: 'orders', field: 'customer_id' }, to: { table: 'customers', field: 'id' } },
      { from: { table: 'lines', field: 'order_id' }, to: { table: 'orders', field: 'id' } },
    ],
  };
}

/** Made up tables with keys between them, the same every time. */
function many(count: number): { tables: DiagramTable[]; links: DiagramLink[] } {
  const tables: DiagramTable[] = [];
  const links: DiagramLink[] = [];
  const alone = Math.ceil(count / 6);
  for (let i = 0; i < count; i++) {
    const fields: DiagramTable['fields'] = [id, { name: 'name', type: 'text' }];
    for (let f = 0; f < i % 5; f++) fields.push({ name: `value_${f + 1}`, type: f % 2 ? 'int' : 'varchar(120)' });
    if (i === 1) for (let f = 0; f < 80; f++) fields.push({ name: `extra_${f}`, type: 'text' });
    if (i > 0 && i < count - alone) {
      const targets = new Set([Math.floor((i - 1) / 4)]);
      if (i % 7 === 0) targets.add(Math.floor(i / 2));
      for (const target of targets) {
        const name = `table_${target}_id`;
        fields.push(ref(name));
        links.push({ from: { table: `t${i}`, field: name }, to: { table: `t${target}`, field: 'id' } });
      }
    }
    tables.push({ id: `t${i}`, title: `table_${i}`, group: i % 3 ? 'public' : 'audit', fields });
  }
  return { tables, links };
}

function Example({ count, height = 620 }: { count: number; height?: number }) {
  const [data] = useState(() => (count === 3 ? shop() : many(count)));
  const [selected, setSelected] = useState<string | undefined>(count === 3 ? 'orders' : 't2');
  return (
    <div className="p-4">
      <Diagram aria-label="Database" {...data} selected={selected} onSelect={setSelected} height={height} />
    </div>
  );
}

const meta: Meta<typeof Example> = { title: 'UI Kit / Data / Diagram', component: Example };
export default meta;

export const ThreeTables: StoryObj<typeof Example> = { args: { count: 3 } };
export const ThirtyTables: StoryObj<typeof Example> = { args: { count: 30 } };
export const HundredAndFiftyTables: StoryObj<typeof Example> = { args: { count: 150 } };
export const Empty: StoryObj<typeof Example> = { args: { count: 0 } };
