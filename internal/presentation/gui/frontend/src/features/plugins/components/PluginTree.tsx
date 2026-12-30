import {
  Component,
  createContext,
  memo,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ComponentType,
  type ReactNode,
} from 'react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Badge, type BadgeProps } from '@/shared/ui/badge';
import { Button, type ButtonProps } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { Card } from '@/shared/ui/card';
import { Checkbox } from '@/shared/ui/checkbox';
import { Code } from '@/shared/ui/code';
import { CodeEditor, type CodeCompletion } from '@/shared/ui/code-editor';
import { Collapsible } from '@/shared/ui/collapsible';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog';
import { createDataTableColumnHelper, DataTable, type DataTableEditing } from '@/shared/ui/data-table';
import type { CellEditorSpec } from '@/shared/ui/data-table-editing';
import { Diagram, type DiagramLink, type DiagramTable } from '@/shared/ui/diagram';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { EmptyState } from '@/shared/ui/empty-state';
import { Field } from '@/shared/ui/field';
import { Input, Textarea } from '@/shared/ui/input';
import { KeyValue } from '@/shared/ui/key-value';
import { Grid, Row, Stack } from '@/shared/ui/layout';
import { Link } from '@/shared/ui/link';
import { SmartLink } from '@/shared/ui/link-hover-popover';
import { Markdown } from '@/shared/ui/markdown';
import { Progress, Separator } from '@/shared/ui/primitives';
import { RadioGroup, RadioGroupItem } from '@/shared/ui/radio-group';
import { SearchableSelect } from '@/shared/ui/searchable-select';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Spinner } from '@/shared/ui/spinner';
import { Split } from '@/shared/ui/split';
import { Switch } from '@/shared/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { Heading, Text } from '@/shared/ui/text';
import { Tree, type TreeItem } from '@/shared/ui/tree';
import { cn } from '@/shared/lib/utils';
import { useDraft } from '../hooks/useDraft';
import { safeAddress, type PanelHandler, type PanelNode } from '../model/panelTree';
import { PluginIcon } from './PluginIcon';
import { PluginOrigin } from './PluginOrigin';

export interface PluginTreeContext {
  pluginName: string;
  locale: Locale;
  /** A hidden panel shows no dialogs over the other tabs. */
  visible: boolean;
  emit: (handler: string, ...args: unknown[]) => void;
  /** Asks the user before a web address opens: it can carry data out. */
  openLink: (url: string) => void;
}

const TreeContext = createContext<PluginTreeContext>({ pluginName: '', locale: 'en', visible: true, emit: () => {}, openLink: () => {} });

/** Calls a function in the plugin. A missing handler does nothing. */
function useEmit() {
  const { emit } = useContext(TreeContext);
  return (handler: PanelHandler | undefined, ...args: unknown[]) => {
    if (handler) emit(handler.handler, ...args);
  };
}

type Drawn<Props> = ComponentType<Props & { nodes: PanelNode[]; children?: ReactNode }>;
type Tone = 'default' | 'muted' | 'info' | 'success' | 'warning' | 'danger';
interface Option {
  value: string;
  label: string;
  description?: string;
}

const BADGES: Record<Tone, BadgeProps['variant']> = {
  default: 'default',
  muted: 'secondary',
  info: 'info',
  success: 'success',
  warning: 'warning',
  danger: 'destructive',
};
const BUTTONS: Record<string, ButtonProps['variant']> = {
  default: 'outline',
  primary: 'default',
  danger: 'destructive',
  ghost: 'ghost',
};

/** Up to so many rows the table is as high as its content, and its columns take the width that they need. */
const SHORT_TABLE = 50;
const TABLE_HEIGHT = 420;

const PanelCard: Drawn<{ title?: string; description?: string; tone?: 'default' | 'muted' }> = ({
  title,
  description,
  tone,
  children,
}) => (
  <Card variant={tone === 'muted' ? 'inset' : 'surface'} padding={tone === 'muted' ? 'md' : 'lg'} className="min-w-0">
    <Stack gap="sm">
      {(title || description) && (
        <div>
          {title && <Heading level={3}>{title}</Heading>}
          {description && (
            <Text tone="muted" size="xs">
              {description}
            </Text>
          )}
        </div>
      )}
      {children}
    </Stack>
  </Card>
);

const PanelTabs: Drawn<{
  value: string;
  onChange: PanelHandler;
  items: Array<{ id: string; label: string; badge?: string }>;
}> = ({ value, onChange, items, children }) => {
  const emit = useEmit();
  return (
    <Tabs value={value} onValueChange={(next) => emit(onChange, next)} className="flex min-h-0 flex-col gap-2">
      <TabsList className="max-w-full self-start overflow-x-auto">
        {items.map((item) => (
          <TabsTrigger key={item.id} value={item.id}>
            {item.label}
            {item.badge && <Badge>{item.badge}</Badge>}
          </TabsTrigger>
        ))}
      </TabsList>
      {items.some((item) => item.id === value) && (
        <TabsContent value={value} className="flex min-h-0 flex-1 flex-col gap-2">
          {children}
        </TabsContent>
      )}
    </Tabs>
  );
};

const PanelSplit: Drawn<{ direction?: 'horizontal' | 'vertical'; initialRatio?: number; minRatio?: number }> = ({
  direction = 'horizontal',
  initialRatio = 0.5,
  minRatio = 0.1,
  nodes,
}) => {
  const { locale } = useContext(TreeContext);
  const box = useRef<HTMLDivElement>(null);
  const [space, setSpace] = useState(0);
  const isRow = direction === 'horizontal';

  // The first size needs the space, which is not known while the panel is hidden or being opened.
  useEffect(() => {
    const element = box.current;
    if (!element || space > 0) return;
    const measure = () => setSpace(isRow ? element.clientWidth : element.clientHeight);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [isRow, space]);

  const min = Math.max(40, Math.min(0.45, Math.max(0, minRatio)) * space);
  const [first, second] = nodes;
  return (
    <div ref={box} className="relative min-h-64 min-w-0 [flex:1_1_0px]">
      <div className="absolute inset-0">
        <Split
          key={space > 0 ? 'measured' : 'unknown'}
          aria-label={t(locale, 'plugins.panel.resize')}
          direction={isRow ? 'row' : 'column'}
          defaultSize={Math.max(min, Math.min(0.95, Math.max(0.05, initialRatio)) * space)}
          min={min}
          minRest={min}
        >
          <Pane node={first} />
          <Pane node={second} />
        </Split>
      </div>
    </div>
  );
};

function Pane({ node }: { node?: PanelNode }) {
  return <Fill node={node ?? null} className="p-1" />;
}

/** These take the whole height, so that a Split inside them can fill what is left. */
const FILLING = new Set(['Fragment', 'Stack', 'Split', 'Tabs']);

function Fill({ node, className }: { node: PanelNode | null; className: string }) {
  const fills = typeof node === 'object' && node !== null && FILLING.has(node.type);
  return (
    <div className={cn('flex h-full min-w-0 flex-col overflow-auto *:shrink-0', fills && '*:grow', className)}>
      {node !== null && <NodeView node={node} />}
    </div>
  );
}

const PanelCollapsible: Drawn<{ title: string; defaultOpen?: boolean; open?: boolean; onChange?: PanelHandler }> = ({
  title,
  defaultOpen,
  open,
  onChange,
  children,
}) => {
  const emit = useEmit();
  return (
    <Collapsible
      title={title}
      {...(open === undefined ? { defaultOpen } : { open })}
      onOpenChange={(next) => emit(onChange, next)}
    >
      <Stack gap="sm">{children}</Stack>
    </Collapsible>
  );
};

interface TableColumn {
  id: string;
  header: string;
  align?: 'start' | 'end';
  width?: number;
  sortable?: boolean;
  mono?: boolean;
  editor?: CellEditorSpec;
}
interface TableRow {
  id: string;
  cells: Record<string, PanelNode>;
  values?: Record<string, string | null>;
  tone?: 'added' | 'changed' | 'removed';
  changed?: string[];
  locked?: string[];
  loading?: string[];
}
const columnHelper = createDataTableColumnHelper<TableRow>();
const NO_IDS: string[] = [];

function textOf(node: PanelNode | undefined): string | number {
  if (node === undefined) return '';
  return typeof node === 'object' ? node.children.map(textOf).join('') : node;
}

function own<T>(record: Record<string, T> | undefined, name: string): T | undefined {
  return record && Object.hasOwn(record, name) ? record[name] : undefined;
}

/** The raw text of a cell: from `values`, or what is shown. */
function rawValue(row: TableRow, column: string): string | null {
  const given = own(row.values, column);
  return given !== undefined ? given : String(textOf(own(row.cells, column)));
}

const ROW_TONES = {
  added: { row: 'bg-success/10 [&>td:first-child]:shadow-[inset_2px_0_0_var(--success)]', label: 'plugins.panel.rowAdded' },
  changed: { row: '[&>td:first-child]:shadow-[inset_2px_0_0_var(--warning)]', label: 'plugins.panel.rowChanged' },
  removed: {
    row: 'bg-destructive/10 line-through decoration-destructive/70 [&>td:first-child]:shadow-[inset_2px_0_0_var(--destructive)]',
    label: 'plugins.panel.rowRemoved',
  },
};

const PanelTable: Drawn<{
  columns: TableColumn[];
  rows: TableRow[];
  sort?: { column: string; direction: 'asc' | 'desc' };
  onSort?: PanelHandler;
  selection?: 'none' | 'single' | 'multiple';
  selected?: string[];
  onSelect?: PanelHandler;
  onOpen?: PanelHandler;
  onEdit?: PanelHandler;
  onEditStart?: PanelHandler;
  hasMore?: boolean;
  onLoadMore?: PanelHandler;
  loading?: boolean;
  empty?: string;
  height?: number;
}> = ({
  columns,
  rows,
  sort,
  onSort,
  selection = 'none',
  selected = NO_IDS,
  onSelect,
  onOpen,
  onEdit,
  onEditStart,
  hasMore,
  onLoadMore,
  loading = false,
  empty,
  height,
}) => {
  const { locale } = useContext(TreeContext);
  const emit = useEmit();
  const tableColumns = useMemo(
    () =>
      columns.map((column) => {
        const className = cn('block', column.align === 'end' && 'text-right tabular-nums', column.mono && 'font-mono');
        return columnHelper.accessor((row) => textOf(row.cells[column.id]), {
          id: column.id,
          // Headers that sort are buttons, which don't take the capitals of the other headers. A `mono` header is a name
          // from somewhere else, like a column of a database, where userId and userid can be two things.
          header: () => (
            <span data-align={column.align} className={column.mono ? 'font-mono normal-case tracking-normal' : 'uppercase'}>
              {column.header}
            </span>
          ),
          cell: ({ row }) => {
            const node = own(row.original.cells, column.id);
            const { tone, changed } = row.original;
            return (
              <span className={className}>
                {tone && column.id === columns[0]?.id && <span className="sr-only">{t(locale, ROW_TONES[tone].label)} </span>}
                {changed?.includes(column.id) && <span className="sr-only">{t(locale, 'plugins.panel.rowChanged')} </span>}
                {own(row.original.values, column.id) === null ? (
                  <span className="rounded border border-dashed border-muted-foreground/40 px-1 font-mono text-[10px] italic text-muted-foreground">
                    NULL
                  </span>
                ) : (
                  node !== undefined && <NodeView node={node} />
                )}
              </span>
            );
          },
          enableSorting: column.sortable ?? false,
          ...(column.width !== undefined && { size: Math.max(24, Math.min(2000, column.width)) }),
        });
      }),
    [columns, locale],
  );
  const editing = useMemo<DataTableEditing<TableRow> | undefined>(() => {
    if (!columns.some((column) => column.editor)) return undefined;
    return {
      locale,
      editor: (id) => {
        const column = columns.find((item) => item.id === id);
        return column?.editor && { ...column.editor, label: column.header };
      },
      cell: (row, column) => ({
        value: rawValue(row, column),
        locked: row.locked?.includes(column),
        loading: row.loading?.includes(column),
      }),
    };
  }, [columns, locale]);
  const selectedIds = useMemo(() => new Set(selected), [selected]);

  const long = height !== undefined || Boolean(hasMore) || rows.length > SHORT_TABLE;
  const openRow = (row: TableRow) => {
    if (selection === 'single' && onSelect && !selectedIds.has(row.id)) emit(onSelect, [row.id]);
    else emit(onOpen, row.id);
  };
  const select = (row: TableRow) => {
    if (selection === 'single' && onSelect && !selectedIds.has(row.id)) emit(onSelect, [row.id]);
  };
  const table = (
    <DataTable
      data={rows}
      columns={tableColumns}
      getRowId={(row) => row.id}
      virtual={long}
      sort={sort && { id: sort.column, desc: sort.direction === 'desc' }}
      onSortChange={
        onSort && ((next) => emit(onSort, { column: next.id, direction: next.desc ? 'desc' : 'asc' }))
      }
      selectedIds={selection === 'none' ? undefined : selectedIds}
      onSelectedIdsChange={selection === 'multiple' && onSelect ? (ids) => emit(onSelect, [...ids]) : undefined}
      onRowClick={onOpen || (selection === 'single' && onSelect) ? openRow : undefined}
      hasMore={hasMore}
      onLoadMore={onLoadMore && (() => emit(onLoadMore))}
      loading={loading && !(hasMore && rows.length > 0)}
      loadingMore={loading && Boolean(hasMore) && rows.length > 0}
      emptyMessage={empty ?? t(locale, 'plugins.panel.noRows')}
      editing={
        editing && {
          ...editing,
          onEdit: (row, column, value, old) => emit(onEdit, { row, column, value, old }),
          onEditStart: (row, column) => emit(onEditStart, { row, column }),
          onEditableClick: select,
        }
      }
      getRowClassName={(row) => (row.tone ? ROW_TONES[row.tone].row : '')}
      getCellClassName={(row, column) => (row.changed?.includes(column) ? 'bg-warning/20' : undefined)}
    />
  );
  if (!long) return <div className="min-w-0">{table}</div>;
  return (
    <div className="min-w-0 shrink-0" style={{ height: Math.max(80, Math.min(4000, height ?? TABLE_HEIGHT)) }}>
      {table}
    </div>
  );
};

interface TreeNodeProps {
  id: string;
  label: string;
  icon?: string;
  badge?: string;
  hasChildren?: boolean;
  children?: TreeNodeProps[];
}

function treeItems(nodes: TreeNodeProps[], selectable: boolean): TreeItem[] {
  return nodes.map((node) => ({
    id: node.id,
    label: node.label,
    icon: node.icon ? <PluginIcon name={node.icon} className="h-3.5 w-3.5 shrink-0 text-muted-foreground" /> : undefined,
    detail: node.badge,
    children: node.children && treeItems(node.children, selectable),
    expandable: node.hasChildren || undefined,
    selectable: selectable || undefined,
  }));
}

const PanelTreeView: Drawn<{
  nodes: never;
  expanded?: string[];
  onExpand?: PanelHandler;
  selected?: string;
  onSelect?: PanelHandler;
  loadingIds?: string[];
  items: TreeNodeProps[];
}> = ({ items, expanded, onExpand, selected, onSelect, loadingIds }) => {
  const { pluginName } = useContext(TreeContext);
  const emit = useEmit();
  const [ownExpanded, setOwnExpanded] = useState<ReadonlySet<string>>(new Set());
  const views = useMemo(() => treeItems(items, Boolean(onSelect)), [items, onSelect]);
  const expandedIds = useMemo(() => (expanded ? new Set(expanded) : ownExpanded), [expanded, ownExpanded]);
  const loading = useMemo(() => new Set(loadingIds), [loadingIds]);
  return (
    <Tree
      aria-label={pluginName}
      items={views}
      expandedIds={expandedIds}
      loadingIds={loading}
      onExpandedChange={(id, open) => {
        if (!expanded) {
          setOwnExpanded((current) => {
            const next = new Set(current);
            if (open) next.add(id);
            else next.delete(id);
            return next;
          });
        }
        emit(onExpand, id, open);
      }}
      selectedId={selected}
      onSelect={(item) => emit(onSelect, item.id)}
    />
  );
};

const PanelKeyValue: Drawn<{ items: Array<{ label: string; value: PanelNode }> }> = ({ items }) => (
  <KeyValue
    items={items.map(({ label, value }) => ({ label, value: value === '' ? undefined : <NodeView node={value} /> }))}
  />
);

const PanelButton: Drawn<{
  tone?: string;
  size?: 'sm' | 'md';
  disabled?: boolean;
  loading?: boolean;
  icon?: string;
  onClick?: PanelHandler;
}> = ({ tone = 'default', size = 'md', disabled, loading, icon, onClick, nodes, children }) => {
  const emit = useEmit();
  const iconOnly = nodes.length === 0;
  const buttonSize = iconOnly ? (size === 'sm' ? 'icon-sm' : 'icon') : size === 'sm' ? 'sm' : 'default';
  return (
    <Button
      type="button"
      variant={BUTTONS[tone]}
      size={buttonSize}
      disabled={disabled || loading}
      aria-label={iconOnly ? icon : undefined}
      className="shrink-0"
      onClick={() => emit(onClick)}
    >
      {loading ? <Spinner size="sm" /> : icon && <PluginIcon name={icon} className="h-3.5 w-3.5 shrink-0" />}
      {children}
    </Button>
  );
};

interface TextFieldProps {
  value?: string;
  onChange?: PanelHandler;
  placeholder?: string;
  disabled?: boolean;
}

const PanelInputField: Drawn<TextFieldProps & { onSubmit?: PanelHandler; type?: 'text' | 'number' | 'password' }> = ({
  value,
  onChange,
  onSubmit,
  placeholder,
  type = 'text',
  disabled,
}) => {
  const emit = useEmit();
  const draft = useDraft(value, (text) => emit(onChange, text));
  return (
    <Input
      type={type}
      value={draft.text}
      placeholder={placeholder}
      disabled={disabled}
      autoComplete={type === 'password' ? 'new-password' : 'off'}
      spellCheck={false}
      onChange={(event) => draft.change(event.target.value)}
      onFocus={draft.enter}
      onBlur={draft.leave}
      onKeyDown={(event) => {
        // Enter that only accepts a word in an input method is not a submit.
        if (event.key !== 'Enter' || event.nativeEvent.isComposing || !onSubmit) return;
        event.preventDefault();
        emit(onSubmit, draft.text);
      }}
    />
  );
};

const PanelTextarea: Drawn<TextFieldProps & { rows?: number }> = ({ value, onChange, rows, placeholder, disabled }) => {
  const emit = useEmit();
  const draft = useDraft(value, (text) => emit(onChange, text));
  return (
    <Textarea
      value={draft.text}
      rows={rows && Math.max(1, Math.min(60, Math.round(rows)))}
      placeholder={placeholder}
      disabled={disabled}
      onChange={(event) => draft.change(event.target.value)}
      onFocus={draft.enter}
      onBlur={draft.leave}
    />
  );
};

const PanelCodeEditor: Drawn<{
  value?: string;
  onChange?: PanelHandler;
  language?: string;
  readOnly?: boolean;
  height?: number;
  onSubmit?: PanelHandler;
  onRun?: PanelHandler;
  onSelection?: PanelHandler;
  completions?: CodeCompletion[];
  schema?: Record<string, string[]>;
}> = ({ value, onChange, language, readOnly, height, onSubmit, onRun, onSelection, completions, schema }) => {
  const { pluginName } = useContext(TreeContext);
  const emit = useEmit();
  const draft = useDraft(value, (text) => emit(onChange, text));
  return (
    <div
      className="min-w-0 shrink-0"
      style={height === undefined ? undefined : { height: Math.max(48, Math.min(4000, height)) }}
      onFocus={draft.enter}
      onBlur={draft.leave}
    >
      <CodeEditor
        aria-label={pluginName}
        value={draft.text}
        onChange={draft.change}
        language={language}
        readOnly={readOnly}
        onSubmit={onSubmit && ((text) => emit(onSubmit, text))}
        onRun={onRun && ((run) => emit(onRun, run))}
        onSelection={onSelection && ((selection) => emit(onSelection, selection))}
        completions={completions}
        schema={schema}
        className={height === undefined ? undefined : 'h-full'}
      />
    </div>
  );
};

const PanelSelect: Drawn<{
  value?: string;
  onChange?: PanelHandler;
  options: Option[];
  placeholder?: string;
  searchable?: boolean;
  disabled?: boolean;
}> = ({ value, onChange, options, placeholder, searchable, disabled }) => {
  const { locale } = useContext(TreeContext);
  const emit = useEmit();
  const label = placeholder ?? t(locale, 'plugins.panel.choose');
  if (searchable || options.some((option) => option.description)) {
    return (
      <SearchableSelect
        value={value ?? ''}
        onValueChange={(next) => emit(onChange, next)}
        options={options.map((option) => ({ value: option.value, label: option.label, sublabel: option.description }))}
        placeholder={label}
        searchPlaceholder={t(locale, 'plugins.panel.search')}
        emptyLabel={t(locale, 'plugins.panel.noMatches')}
        countNoun=""
        searchableThreshold={searchable ? 0 : Infinity}
        disabled={disabled}
        className="min-w-0"
      />
    );
  }
  // By place in the list, because the select does not take an empty value, and a plugin may have one.
  const index = options.findIndex((option) => option.value === value);
  return (
    <Select
      value={index < 0 ? '' : String(index)}
      onValueChange={(next) => next !== '' && emit(onChange, options[Number(next)].value)}
      disabled={disabled}
    >
      <SelectTrigger>
        <SelectValue placeholder={label} />
      </SelectTrigger>
      <SelectContent>
        {options.map((option, place) => (
          <SelectItem key={option.value} value={String(place)}>
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
};

interface ToggleProps {
  checked?: boolean;
  onChange?: PanelHandler;
  label?: string;
  disabled?: boolean;
}

function toggle(Control: typeof Switch | typeof Checkbox): Drawn<ToggleProps> {
  return function PanelToggle({ checked = false, onChange, label, disabled }) {
    const emit = useEmit();
    return (
      <label className="flex w-fit cursor-pointer items-center gap-2 text-xs has-disabled:cursor-not-allowed">
        <Control checked={checked} disabled={disabled} onCheckedChange={(next) => emit(onChange, next === true)} />
        {label}
      </label>
    );
  };
}

const PanelRadioGroup: Drawn<{ value?: string; onChange?: PanelHandler; options: Option[]; disabled?: boolean }> = ({
  value = '',
  onChange,
  options,
  disabled,
}) => {
  const emit = useEmit();
  return (
    <RadioGroup value={value} onValueChange={(next) => emit(onChange, next)} disabled={disabled}>
      {options.map((option) => (
        <RadioGroupItem key={option.value} value={option.value}>
          {option.label}
          {option.description && <span className="block text-[10.5px] text-muted-foreground">{option.description}</span>}
        </RadioGroupItem>
      ))}
    </RadioGroup>
  );
};

/** These find the label of the field by themselves. */
const LABELLED = new Set(['Input', 'Textarea', 'Select', 'RadioGroup', 'CodeEditor']);

const PanelField: Drawn<{ label: string; hint?: string; error?: string; required?: boolean }> = ({
  label,
  hint,
  error,
  required,
  nodes,
  children,
}) => {
  const { locale } = useContext(TreeContext);
  const [only] = nodes;
  const single = nodes.length === 1 && typeof only === 'object' && LABELLED.has(only.type);
  return (
    <Field
      group={!single}
      label={
        <>
          {label}
          {required && (
            <>
              <span aria-hidden className="text-destructive">
                *
              </span>
              <span className="sr-only">{t(locale, 'plugins.panel.required')}</span>
            </>
          )}
        </>
      }
      hint={hint}
      error={error}
    >
      {children}
    </Field>
  );
};

const PanelCode: Drawn<{ block?: boolean; language?: string }> = ({ block, language, nodes }) => {
  const { locale } = useContext(TreeContext);
  return (
    <Code block={block} language={language} locale={locale}>
      {nodes.map(textOf).join('')}
    </Code>
  );
};

const PanelLink = ({ href, children }: { href: string; children: ReactNode }) => {
  const { openLink } = useContext(TreeContext);
  // A mail address only starts a draft, which the user sends or not.
  if (href.startsWith('mailto:')) return <SmartLink href={href}>{children}</SmartLink>;
  return (
    <Link href={href} onOpen={openLink}>
      {children}
    </Link>
  );
};

const PanelMarkdown: Drawn<{ content: string }> = ({ content }) => {
  const { locale } = useContext(TreeContext);
  return (
    <Markdown
      content={content}
      variant="document"
      // A link of a chat can also open a file of the computer. One from a plugin only opens a web address.
      renderLink={({ href, children }) => {
        const address = safeAddress(href);
        return address ? <PanelLink href={address}>{children}</PanelLink> : <span>{children}</span>;
      }}
      renderCodeBlock={({ language, code }) => (
        <Code block language={language} locale={locale}>
          {code}
        </Code>
      )}
    />
  );
};

/** The way of a second dialog after the user closed the first one, so that a plugin can't lock the app with dialogs. */
const DIALOG_PAUSE_MS = 1000;

const PanelConfirmDialog: Drawn<{
  open: boolean;
  title: string;
  description?: string;
  confirmLabel?: string;
  danger?: boolean;
  onConfirm: PanelHandler;
  onCancel: PanelHandler;
}> = ({ open, title, description, confirmLabel, danger, onConfirm, onCancel }) => {
  const { pluginName, locale, visible } = useContext(TreeContext);
  const emit = useEmit();
  // Closes also when the plugin does not answer. It opens again after the plugin has closed it too.
  const [answered, setAnswered] = useState(false);
  const [paused, setPaused] = useState(false);
  const confirmed = useRef(false);

  useEffect(() => {
    if (open) return;
    setAnswered(false);
    confirmed.current = false;
  }, [open]);
  useEffect(() => {
    if (!paused) return;
    const timer = setTimeout(() => setPaused(false), DIALOG_PAUSE_MS);
    return () => clearTimeout(timer);
  }, [paused]);

  return (
    <ConfirmDialog
      open={open && visible && !answered && !paused}
      title={
        <>
          <PluginOrigin name={pluginName} locale={locale} />
          {title}
        </>
      }
      description={description}
      confirmLabel={confirmLabel || t(locale, 'plugins.panel.confirm')}
      cancelLabel={t(locale, 'plugins.cancel')}
      destructive={danger}
      onConfirm={() => {
        confirmed.current = true;
        emit(onConfirm);
      }}
      onClose={() => {
        setAnswered(true);
        // The dialog also closes after a confirmation, and that is not a refusal.
        if (confirmed.current) return;
        setPaused(true);
        emit(onCancel);
      }}
    />
  );
};

const PanelMenu: Drawn<{
  label: string;
  icon?: string;
  items: Array<{ id: string; label: string; icon?: string; danger?: boolean; disabled?: boolean }>;
  onSelect: PanelHandler;
}> = ({ label, icon, items, onSelect }) => {
  const { pluginName, locale } = useContext(TreeContext);
  const emit = useEmit();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" className="shrink-0">
          {icon && <PluginIcon name={icon} />}
          {label}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuLabel>
          <PluginOrigin name={pluginName} locale={locale} />
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {items.map((item) => (
          <DropdownMenuItem
            key={item.id}
            destructive={item.danger}
            disabled={item.disabled}
            onSelect={() => emit(onSelect, item.id)}
          >
            {item.icon && <PluginIcon name={item.icon} />}
            {item.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
};

const PanelEmptyState: Drawn<{ icon?: string; title: string; description?: string }> = ({
  icon,
  title,
  description,
  nodes,
  children,
}) => (
  <EmptyState
    icon={icon && <PluginIcon name={icon} className="h-5 w-5" />}
    title={title}
    action={nodes.length > 0 && <Row justify="center">{children}</Row>}
  >
    {description}
  </EmptyState>
);

const PanelDiagram: Drawn<{
  tables: DiagramTable[];
  links?: DiagramLink[];
  selected?: string;
  onSelect?: PanelHandler;
  onOpen?: PanelHandler;
  height?: number;
}> = ({ tables, links, selected, onSelect, onOpen, height }) => {
  const { pluginName, locale } = useContext(TreeContext);
  const emit = useEmit();
  return (
    <Diagram
      aria-label={pluginName}
      locale={locale}
      tables={tables}
      links={links}
      selected={selected}
      // Without onOpen, Enter selects.
      onSelect={onSelect && ((id) => emit(onSelect, id))}
      onOpen={onOpen && ((id) => emit(onOpen, id))}
      height={height === undefined ? undefined : Math.max(160, Math.min(4000, height))}
      className="shrink-0"
    />
  );
};

/** How each component of `components.json` is drawn. A test checks that none is missing. */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export const DRAWN: Record<string, Drawn<any>> = {
  Fragment: ({ children }) => <>{children}</>,
  Stack: ({ nodes: _, ...props }) => <Stack {...props} />,
  Row: ({ nodes: _, ...props }) => <Row {...props} />,
  Grid: ({ nodes: _, ...props }) => <Grid {...props} />,
  Card: PanelCard,
  Tabs: PanelTabs,
  Separator: () => <Separator />,
  Split: PanelSplit,
  Collapsible: PanelCollapsible,
  Table: PanelTable,
  Tree: PanelTreeView,
  KeyValue: PanelKeyValue,
  // Without a width of its own it would fill the whole line of a Stack.
  Badge: ({ tone = 'muted', children }) => (
    <Badge variant={BADGES[tone as Tone]} className="w-fit">
      {children}
    </Badge>
  ),
  Progress: ({ value = 0, tone, size }) => <Progress value={value} tone={tone} size={size} />,
  Button: PanelButton,
  Input: PanelInputField,
  Textarea: PanelTextarea,
  Select: PanelSelect,
  Switch: toggle(Switch),
  Checkbox: toggle(Checkbox),
  RadioGroup: PanelRadioGroup,
  Field: PanelField,
  Heading: ({ level, children }) => <Heading level={level}>{children}</Heading>,
  Text: ({ nodes: _, ...props }) => <Text {...props} />,
  Code: PanelCode,
  Markdown: PanelMarkdown,
  Link: ({ href, nodes, children }) => <PanelLink href={href}>{nodes.length > 0 ? children : href}</PanelLink>,
  Icon: ({ name }) => <PluginIcon name={name} />,
  EmptyState: PanelEmptyState,
  Callout: ({ tone, title, nodes, children }) => (
    <Callout tone={tone} title={title}>
      {nodes.length > 0 && children}
    </Callout>
  ),
  Spinner: ({ label }) => (
    <span role="status" className="inline-flex items-center gap-2 text-xs text-muted-foreground">
      <Spinner />
      {label}
    </span>
  ),
  ConfirmDialog: PanelConfirmDialog,
  Menu: PanelMenu,
  CodeEditor: PanelCodeEditor,
  Diagram: PanelDiagram,
};

/** Only the names in `components.json` get here: `readPanelTree` drops everything else. */
const NodeView = memo(function NodeView({ node }: { node: PanelNode }) {
  if (typeof node !== 'object') return <>{node}</>;
  const Drawing = DRAWN[node.type];
  if (!Drawing) return null;
  const { nodes, ...props } = node.props;
  return (
    <Drawing {...props} {...(node.type === 'Tree' && { items: nodes })} nodes={node.children}>
      {node.children.length > 0 && <Nodes nodes={node.children} />}
    </Drawing>
  );
});

function Nodes({ nodes }: { nodes: PanelNode[] }) {
  const used = new Set<string>();
  return nodes.map((node, index) => {
    let key = typeof node === 'object' && node.key !== undefined ? `k:${node.key}` : `i:${index}`;
    if (used.has(key)) key = `d:${index}`;
    used.add(key);
    return <NodeView key={key} node={node} />;
  });
}

class DrawingBoundary extends Component<{ onError: (error: Error) => void; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidCatch(error: Error) {
    this.props.onError(error);
  }

  render() {
    return this.state.failed ? null : this.props.children;
  }
}

export interface PluginTreeProps extends PluginTreeContext {
  root: PanelNode | null;
  /** An error while drawing stays in this panel. */
  onError: (error: Error) => void;
}

/** Draws a checked tree with the components of Conduit. */
export function PluginTree({ root, onError, pluginName, locale, visible, emit, openLink }: PluginTreeProps) {
  const context = useMemo(() => ({ pluginName, locale, visible, emit, openLink }), [pluginName, locale, visible, emit, openLink]);
  return (
    <DrawingBoundary onError={onError}>
      <TreeContext.Provider value={context}>
        <Fill node={root} className="p-3 text-xs text-foreground" />
      </TreeContext.Provider>
    </DrawingBoundary>
  );
}
