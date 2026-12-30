import { useCallback, useMemo, useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { sql } from '@codemirror/lang-sql';
import { Columns3, Database, Table2 } from 'lucide-react';
import { CodeEditor } from './code-editor';
import { createDataTableColumnHelper, DataTable } from './data-table';
import { Field } from './field';
import { KeyValue } from './key-value';
import { Split } from './split';
import { Tree, type TreeItem } from './tree';

const meta: Meta = { title: 'UI Kit / Data', tags: ['autodocs'] };
export default meta;

const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const TABLE_ICON = <Table2 className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />;
const COLUMN_ICON = <Columns3 className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />;

function SchemaTree() {
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set(['main']));
  const [selected, setSelected] = useState('orders');
  const [columns, setColumns] = useState<Record<string, TreeItem[]>>({});
  const items: TreeItem[] = [
    {
      id: 'main',
      label: 'main',
      icon: <Database className="h-3.5 w-3.5 shrink-0 text-primary" />,
      children: ['customers', 'orders', 'broken'].map((name) => ({
        id: name,
        label: name,
        icon: TABLE_ICON,
        detail: 'table',
        expandable: true,
        selectable: true,
        children: columns[name],
      })),
    },
  ];
  return (
    <Tree
      aria-label="Database"
      className="w-64 p-3"
      items={items}
      expandedIds={expanded}
      onExpandedChange={(id, open) =>
        setExpanded((current) => new Set(open ? [...current, id] : [...current].filter((other) => other !== id)))
      }
      selectedId={selected}
      onSelect={(item) => setSelected(item.id)}
      onLoadChildren={async ({ id }) => {
        await wait(600);
        if (id === 'broken') throw new Error('no access');
        const loaded = ['id', 'created_at'].map((name) => ({ id: `${id}.${name}`, label: name, icon: COLUMN_ICON }));
        setColumns((current) => ({ ...current, [id]: loaded }));
      }}
    />
  );
}

export const TreeWithLoading: StoryObj = { render: () => <SchemaTree /> };

interface Order {
  id: string;
  customer: string;
  status: string;
  total: number;
}

const makeOrders = (from: number, count: number): Order[] =>
  Array.from({ length: count }, (_, i) => ({
    id: String(from + i),
    customer: `customer-${((from + i) * 7919) % 1000}@example.com`,
    status: ['paid', 'pending', 'refunded'][(from + i) % 3],
    total: ((from + i) * 37) % 50_000,
  }));

const helper = createDataTableColumnHelper<Order>();
const orderColumns = helper.columns([
  helper.accessor('id', { header: 'Id', size: 80 }),
  helper.accessor('customer', { header: 'Customer', size: 240 }),
  helper.accessor('status', { header: 'Status', size: 100 }),
  helper.accessor('total', { header: 'Total', size: 100, cell: (info) => (info.getValue() / 100).toFixed(2) }),
]);
const orderId = (order: Order) => order.id;

function OrdersTable({ data }: { data: Order[] }) {
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [opened, setOpened] = useState<Order>();
  return (
    <div className="flex h-96 flex-col gap-2 p-6">
      <div className="text-[11px] text-muted-foreground">
        {data.length} rows, {selected.size} selected{opened && `, opened ${opened.id}`}
      </div>
      <div className="min-h-0 flex-1 overflow-hidden rounded-lg border border-border">
        <DataTable
          virtual
          data={data}
          columns={orderColumns}
          getRowId={orderId}
          onRowClick={setOpened}
          selectedIds={selected}
          onSelectedIdsChange={setSelected}
        />
      </div>
    </div>
  );
}

const TEN_THOUSAND = makeOrders(1, 10_000);
export const TableWith10000Rows: StoryObj = { render: () => <OrdersTable data={TEN_THOUSAND} /> };

function PagedTable() {
  const [data, setData] = useState(() => makeOrders(1, 50));
  const [loadingMore, setLoadingMore] = useState(false);
  const loadMore = useCallback(async () => {
    setLoadingMore(true);
    await wait(500);
    setData((current) => [...current, ...makeOrders(current.length + 1, 50)]);
    setLoadingMore(false);
  }, []);
  return (
    <div className="h-80 p-6">
      <DataTable
        virtual
        data={data}
        columns={orderColumns}
        getRowId={orderId}
        hasMore={data.length < 200}
        loadingMore={loadingMore}
        onLoadMore={loadMore}
        className="rounded-lg border border-border"
      />
    </div>
  );
}

export const TableThatLoadsMore: StoryObj = { render: () => <PagedTable /> };

export const TableStates: StoryObj = {
  render: () => (
    <div className="grid grid-cols-2 gap-4 p-6">
      <DataTable data={[]} columns={orderColumns} loading className="rounded-lg border border-border" />
      <DataTable data={[]} columns={orderColumns} className="rounded-lg border border-border" />
    </div>
  ),
};

const ORDER_DETAILS = [
  { label: 'id', value: '1042', copyText: '1042' },
  { label: 'customer', value: 'ana@example.com', copyText: 'ana@example.com' },
  { label: 'note', value: null },
  { label: 'payload', value: '{"source":"wallet","token":"tok_1f4c0a77be","retry":false}' },
];

export const KeyValueList: StoryObj = {
  render: () => <KeyValue className="w-80 p-6" items={ORDER_DETAILS} />,
};

export const SplitPanes: StoryObj = {
  render: () => (
    <div className="h-80 p-6">
      <Split aria-label="Resize schema" defaultSize={200} min={120} max={360} className="rounded-lg border border-border">
        <SchemaTree />
        <Split aria-label="Resize details" direction="column" pane="second" defaultSize={110} min={60} minRest={60}>
          <div className="p-3 text-xs text-muted-foreground">Rows</div>
          <KeyValue className="p-3" items={ORDER_DETAILS} />
        </Split>
      </Split>
    </div>
  ),
};

function QueryEditor() {
  const [query, setQuery] = useState('select id, total\nfrom orders\nwhere status = \'paid\'\norder by total desc;');
  const [ran, setRan] = useState<string>();
  const extensions = useMemo(
    () => [sql({ schema: { orders: ['id', 'customer', 'status', 'total'], customers: ['id', 'email'] } })],
    [],
  );
  return (
    <div className="w-96 space-y-4 p-6">
      <Field label="Query" hint="Cmd or Ctrl + Enter runs it.">
        <CodeEditor value={query} onChange={setQuery} onSubmit={setRan} extensions={extensions} lineNumbers />
      </Field>
      {ran && <div className="text-[11px] text-muted-foreground">Ran {ran.length} characters</div>}
      <Field label="Empty" error="Write a query first.">
        <CodeEditor value="" language="sql" placeholder="select …" />
      </Field>
      <Field label="Read only">
        <CodeEditor value={'{ "status": "paid" }'} language="json" readOnly />
      </Field>
    </div>
  );
}

export const CodeEditors: StoryObj = { render: () => <QueryEditor /> };

const SCHEMA = { users: ['id', 'email', 'name'], 'audit.events': ['id', 'at'] };
const WORDS = [{ label: 'order_total', kind: 'function' as const, detail: '(order_id)' }];

function SqlWithSchema() {
  const [query, setQuery] = useState('select u. from users u;');
  const [run, setRun] = useState('');
  const [selection, setSelection] = useState('');
  return (
    <div className="w-[32rem] space-y-2 p-6 pb-64">
      <CodeEditor
        aria-label="Query"
        language="postgresql"
        value={query}
        onChange={setQuery}
        schema={SCHEMA}
        completions={WORDS}
        onRun={({ text, from, to }) => setRun(from === to ? `all, cursor at ${from}` : text.slice(from, to))}
        onSelection={({ from, to }) => setSelection(`${from}–${to}`)}
        lineNumbers
      />
      <div className="text-[11px] text-muted-foreground">
        {selection} {run}
      </div>
    </div>
  );
}

export const CodeWithCompletions: StoryObj = { render: () => <SqlWithSchema /> };
