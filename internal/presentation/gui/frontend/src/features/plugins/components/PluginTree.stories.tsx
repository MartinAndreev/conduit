import type { Meta, StoryObj } from '@storybook/react';
import type { ReactNode } from 'react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { Card } from '@/shared/ui/card';
import { Checkbox } from '@/shared/ui/checkbox';
import { Code } from '@/shared/ui/code';
import { createDataTableColumnHelper, DataTable } from '@/shared/ui/data-table';
import { Field } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { KeyValue } from '@/shared/ui/key-value';
import { Grid, Row, Stack } from '@/shared/ui/layout';
import { Progress, Separator } from '@/shared/ui/primitives';
import { RadioGroup, RadioGroupItem } from '@/shared/ui/radio-group';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { Heading, Text } from '@/shared/ui/text';
import { readPanelTree } from '../model/panelTree';
import { PluginIcon } from './PluginIcon';
import { PluginTree } from './PluginTree';

const h = (type: string, props: Record<string, unknown> = {}, ...children: unknown[]) => ({ type, props, children });
const fn = { $handler: 'h1' };

function Drawn({ root }: { root: unknown }) {
  return (
    <PluginTree
      root={readPanelTree(root, console.warn).root}
      pluginName="Database"
      locale="en"
      visible
      emit={(handler, ...args) => console.info(handler, args)}
      openLink={(url) => console.info(url)}
      onError={console.error}
    />
  );
}

const meta: Meta = { title: 'Plugins / Panel tree' };
export default meta;

const settings = h(
  'Stack',
  { gap: 'md' },
  h('Heading', { level: 2 }, 'Connection'),
  h('Text', { tone: 'muted', size: 'xs' }, 'The settings are kept for this project.'),
  h('Callout', { tone: 'warning', title: 'Read only' }, 'The server does not take changes.'),
  h(
    'Grid',
    { columns: 2, gap: 'md' },
    h('Field', { label: 'Host', hint: 'A name or an address' }, h('Input', { value: 'localhost', onChange: fn })),
    h(
      'Field',
      { label: 'Mode' },
      h('Select', {
        value: 'read',
        onChange: fn,
        options: [
          { value: 'read', label: 'Read' },
          { value: 'write', label: 'Write' },
        ],
      }),
    ),
  ),
  h(
    'Card',
    { title: 'Server', description: 'What it says about itself' },
    h('KeyValue', {
      items: [
        { label: 'Version', value: '17.2' },
        { label: 'State', value: h('Badge', { tone: 'success' }, 'ready') },
      ],
    }),
    h('Progress', { value: 40 }),
  ),
  h('Switch', { checked: true, label: 'Use TLS', onChange: fn }),
  h('Checkbox', { checked: false, label: 'Show system tables', onChange: fn }),
  h('RadioGroup', {
    value: 'fast',
    onChange: fn,
    options: [
      { value: 'fast', label: 'Fast' },
      { value: 'safe', label: 'Safe' },
    ],
  }),
  h('Separator'),
  h('Table', {
    columns: [
      { id: 'name', header: 'Name', mono: true },
      { id: 'size', header: 'Size', align: 'end' },
    ],
    rows: [
      { id: '1', cells: { name: 'orders', size: 128 } },
      { id: '2', cells: { name: 'customers', size: 1024 } },
    ],
  }),
  h('Code', { block: true, language: 'sql' }, 'select * from orders;'),
  h(
    'Row',
    { gap: 'sm', justify: 'end' },
    h('Button', { tone: 'ghost', onClick: fn }, 'Cancel'),
    h('Button', { tone: 'primary', icon: 'check', onClick: fn }, 'Save'),
  ),
);

const column = createDataTableColumnHelper<{ id: string; name: string; size: number }>();

/** The same screen, made by hand from the shared components. */
function DirectSettings() {
  return (
    <Stack gap="md">
      <Heading level={2}>Connection</Heading>
      <Text tone="muted" size="xs">
        The settings are kept for this project.
      </Text>
      <Callout tone="warning" title="Read only">
        The server does not take changes.
      </Callout>
      <Grid columns={2} gap="md">
        <Field label="Host" hint="A name or an address">
          <Input defaultValue="localhost" />
        </Field>
        <Field label="Mode">
          <Select defaultValue="read">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="read">Read</SelectItem>
              <SelectItem value="write">Write</SelectItem>
            </SelectContent>
          </Select>
        </Field>
      </Grid>
      <Card padding="lg">
        <Stack gap="sm">
          <div>
            <Heading level={3}>Server</Heading>
            <Text tone="muted" size="xs">
              What it says about itself
            </Text>
          </div>
          <KeyValue
            items={[
              { label: 'Version', value: '17.2' },
              { label: 'State', value: <Badge variant="success">ready</Badge> },
            ]}
          />
          <Progress value={40} />
        </Stack>
      </Card>
      <label className="flex w-fit items-center gap-2 text-xs">
        <Switch defaultChecked />
        Use TLS
      </label>
      <label className="flex w-fit items-center gap-2 text-xs">
        <Checkbox />
        Show system tables
      </label>
      <RadioGroup defaultValue="fast">
        <RadioGroupItem value="fast">Fast</RadioGroupItem>
        <RadioGroupItem value="safe">Safe</RadioGroupItem>
      </RadioGroup>
      <Separator />
      <DataTable
        data={[
          { id: '1', name: 'orders', size: 128 },
          { id: '2', name: 'customers', size: 1024 },
        ]}
        getRowId={(row) => row.id}
        columns={[
          column.accessor('name', {
            header: 'Name',
            enableSorting: false,
            cell: (cell) => <span className="font-mono">{cell.getValue()}</span>,
          }),
          column.accessor('size', {
            header: () => <span data-align="end">Size</span>,
            enableSorting: false,
            cell: (cell) => <span className="block text-right tabular-nums">{cell.getValue()}</span>,
          }),
        ]}
      />
      <Code block language="sql">
        select * from orders;
      </Code>
      <Row gap="sm" justify="end">
        <Button variant="ghost">Cancel</Button>
        <Button>
          <PluginIcon name="check" />
          Save
        </Button>
      </Row>
    </Stack>
  );
}

function Side({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="w-[420px]">
      <p className="px-3 pt-3 text-[11px] text-muted-foreground">{name}</p>
      <div data-testid={name}>{children}</div>
    </div>
  );
}

export const NextToTheSameScreenByHand: StoryObj = {
  render: () => (
    <div className="flex gap-6">
      <Side name="plugin">
        <Drawn root={settings} />
      </Side>
      <Side name="by-hand">
        <div className="p-3 text-xs">
          <DirectSettings />
        </div>
      </Side>
    </div>
  ),
};

export const OtherComponents: StoryObj = {
  render: () => (
    <div className="h-screen">
      <Drawn
        root={h(
          'Split',
          { initialRatio: 0.4 },
          h(
            'Stack',
            {},
            h('Tabs', { value: 'a', onChange: fn, items: [{ id: 'a', label: 'Schema', badge: '3' }, { id: 'b', label: 'Log' }] },
              h('Tree', {
                expanded: ['1'],
                selected: '2',
                loadingIds: ['4'],
                onSelect: fn,
                nodes: [
                  { id: '1', label: 'public', icon: 'database', children: [{ id: '2', label: 'orders', icon: 'table', badge: '128' }] },
                  { id: '4', label: 'archive', icon: 'folder', hasChildren: true },
                ],
              }),
            ),
            h('Collapsible', { title: 'More', defaultOpen: true }, h('Text', {}, 'Inside')),
            h('Menu', { label: 'Actions', icon: 'zap', onSelect: fn, items: [{ id: 'a', label: 'Copy', icon: 'copy' }, { id: 'b', label: 'Drop', danger: true }] }),
            h('Spinner', { label: 'Reading' }),
          ),
          h(
            'Stack',
            {},
            h('Card', { title: 'Muted', tone: 'muted' }, h('Badge', {}, 'muted'), h('Icon', { name: 'star' })),
            h('Markdown', { content: '## Notes\n\nA [link](https://example.com), `code` and ![a picture](https://example.com/x.png).' }),
            h('Link', { href: 'https://example.com' }),
            h('Textarea', { value: 'Two\nlines', onChange: fn, rows: 3 }),
            h('Select', { searchable: true, options: [{ value: 'a', label: 'One' }], onChange: fn, placeholder: 'Find one' }),
            h('CodeEditor', { value: 'select 1;', language: 'sql', height: 120, onChange: fn }),
            h('EmptyState', { icon: 'inbox', title: 'Nothing yet', description: 'Run a query first.' }, h('Button', { onClick: fn }, 'Run')),
          ),
        )}
      />
    </div>
  ),
};

export const Dialog: StoryObj = {
  render: () => (
    <Drawn root={h('ConfirmDialog', { open: true, title: 'Drop orders?', description: 'All rows are deleted.', danger: true, onConfirm: fn, onCancel: fn })} />
  ),
};

export const EditableTable: StoryObj = {
  render: () => (
    <Drawn
      root={h('Table', {
        columns: [
          { id: 'name', header: 'Name', editor: { type: 'text', nullable: true } },
          { id: 'email', header: 'Email', editor: { type: 'text' } },
          { id: 'salary', header: 'Salary', align: 'end', editor: { type: 'number' } },
          { id: 'id', header: 'Id', mono: true },
        ],
        rows: [
          { id: '1', cells: { name: 'Ann', email: 'ann@example.com', salary: '5,200.00', id: '1' }, values: { salary: '5200.00' } },
          { id: '2', cells: { name: '', email: 'new@example.com', salary: '1.00', id: '2' }, values: { name: null }, tone: 'added' },
          { id: '3', cells: { name: 'Bob', email: 'bob@example.org', salary: '4,100.50', id: '3' }, tone: 'changed', changed: ['email'] },
          { id: '4', cells: { name: '', email: 'gone@example.com', salary: '0', id: '4' }, tone: 'removed', locked: ['name', 'email', 'salary'] },
        ],
        onEdit: fn,
        onEditStart: fn,
      })}
    />
  ),
};

export const EntityDiagram: StoryObj = {
  render: () => (
    <Drawn
      root={h('Diagram', {
        tables: [
          { id: 'u', title: 'users', fields: [{ name: 'id', type: 'int', key: 'primary' }] },
          { id: 'o', title: 'orders', fields: [{ name: 'user_id', type: 'int', key: 'foreign' }] },
        ],
        links: [{ from: { table: 'o', field: 'user_id' }, to: { table: 'u', field: 'id' } }],
        onSelect: fn,
      })}
    />
  ),
};
