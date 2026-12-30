import { useCallback, useEffect, useRef, useState, type ClipboardEvent, type KeyboardEvent, type ReactNode } from 'react';
import { Check } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';
import { Button } from './button';
import { CodeEditor } from './code-editor';
import { booleanOf, type CellValue, type OpenCell } from './data-table-editing';
import { Input, Textarea } from './input';
import { Popover, PopoverAnchor, PopoverContent } from './popover';
import { Spinner } from './spinner';

export type CellMove = 'stay' | 'next' | 'previous';

export interface CellEditorProps {
  open: OpenCell;
  cell: CellValue;
  locale: Locale;
  /** Names the field for screen readers. */
  label: string;
  /** The field grows to the left, so that it does not leave the table. */
  alignEnd: boolean;
  /** Marks everything that belongs to the editor, also what is drawn outside of the table. */
  owner: string;
  onDraft: (value: string | null) => void;
  /** Saves the draft, or `value` when it is given. */
  onSave: (move: CellMove, value?: string | null) => void;
  onCancel: () => void;
  /** The element that holds the keyboard focus. */
  focusRef: { current: HTMLElement | null };
}

const PLACEHOLDERS: Record<string, string> = { date: 'YYYY-MM-DD', time: 'HH:MM:SS', datetime: 'YYYY-MM-DD HH:MM:SS' };

const isMod = (event: KeyboardEvent) => event.metaKey || event.ctrlKey;

/** A key that belongs to an input method. Safari, and so the window on macOS, ends the composition before its last Enter. */
const isComposing = (event: KeyboardEvent) => event.nativeEvent.isComposing || event.keyCode === 229;

/** Somebody else changed the cell after the user began to type. */
const isOutdated = ({ open, cell }: CellEditorProps) => open.draft !== undefined && !cell.loading && cell.value !== open.base;

/** The keys that every editor has. True when the key was taken. */
function useEditorKeys({ open, cell, onSave, onCancel }: CellEditorProps) {
  return (event: KeyboardEvent): boolean => {
    if (isComposing(event)) return false;
    if (event.key === 'Escape') onCancel();
    else if (event.key === 'Tab') onSave(event.shiftKey ? 'previous' : 'next');
    else if (open.editor.nullable && !cell.loading && isMod(event) && event.altKey && event.code === 'KeyN') {
      onSave('stay', null);
    } else return false;
    event.preventDefault();
    return true;
  };
}

function useAutoFocus({ focusRef, cell: { loading } }: CellEditorProps) {
  const element = useRef<HTMLElement | null>(null);
  // Selects the value, also when it arrives after the editor is open.
  useEffect(() => {
    if (!loading && element.current instanceof HTMLInputElement) element.current.select();
  }, [loading]);
  return useCallback(
    (node: HTMLElement | null) => {
      focusRef.current = node;
      if (!node || element.current === node) return;
      element.current = node;
      // A popover is not at its place yet, and scrolling to it would move the panel.
      node.focus({ preventScroll: node.closest('[data-radix-popper-content-wrapper]') !== null });
      if (node instanceof HTMLInputElement) node.select();
      else if (node instanceof HTMLTextAreaElement) node.setSelectionRange(node.value.length, node.value.length);
    },
    [focusRef],
  );
}

function NullButton({ locale, onSave }: Pick<CellEditorProps, 'locale' | 'onSave'>) {
  return (
    <Button
      type="button"
      variant="secondary"
      size="sm"
      className="shrink-0 px-1.5 font-mono text-[10px]"
      aria-label={t(locale, 'ui.cell.setNull')}
      title={t(locale, 'ui.cell.setNullKeys')}
      aria-keyshortcuts="Control+Alt+N Meta+Alt+N"
      // The field keeps the focus, so that Escape and Tab still work.
      onMouseDown={(event) => event.preventDefault()}
      onClick={() => onSave('stay', null)}
    >
      NULL
    </Button>
  );
}

/** Drawn outside of the table, so that no scroller cuts it off. */
function Floating({
  owner,
  label,
  onEscape,
  children,
  className,
}: {
  owner: string;
  label?: string;
  onEscape?: () => void;
  children: ReactNode;
  className?: string;
}) {
  return (
    <PopoverContent
      aria-label={label}
      onEscapeKeyDown={(event) => {
        event.preventDefault();
        onEscape?.();
      }}
      data-cell-editor={owner}
      sideOffset={2}
      className={className}
      onOpenAutoFocus={(event) => event.preventDefault()}
      onCloseAutoFocus={(event) => event.preventDefault()}
      // The table decides when the editor closes.
      onInteractOutside={(event) => event.preventDefault()}
      onFocusOutside={(event) => event.preventDefault()}
    >
      {children}
    </PopoverContent>
  );
}

function Problem(props: CellEditorProps) {
  const { open, locale } = props;
  return (
    <>
      {open.problem && (
        <p role="alert" className="text-[11px] text-destructive">
          {t(locale, `ui.cell.problem.${open.problem}`)}
        </p>
      )}
      {isOutdated(props) && (
        <p role="status" className="text-[11px] text-warning">
          {t(locale, 'ui.cell.outdated')}
        </p>
      )}
    </>
  );
}

function InlineEditor(props: CellEditorProps) {
  const { open, cell, locale, label, alignEnd, owner, onDraft, onSave } = props;
  const keys = useEditorKeys(props);
  const ref = useAutoFocus(props);
  const value = open.draft !== undefined ? open.draft : cell.value;
  const { type } = open.editor;
  // The field would silently drop the line breaks. With them in the draft a long field takes its place.
  const onPaste = (event: ClipboardEvent<HTMLInputElement>) => {
    const pasted = event.clipboardData.getData('text').replace(/\r\n?/g, '\n');
    if (type !== 'text' || cell.loading || !pasted.replace(/\n+$/, '').includes('\n')) return;
    event.preventDefault();
    const { value: text, selectionStart, selectionEnd } = event.currentTarget;
    onDraft(text.slice(0, selectionStart ?? text.length) + pasted + text.slice(selectionEnd ?? text.length));
  };
  return (
    <Popover open={open.problem !== undefined || isOutdated(props)}>
      <PopoverAnchor asChild>
        <div
          className={cn(
            'absolute top-1/2 z-[5] flex w-full min-w-44 -translate-y-1/2 items-center gap-1 rounded-md bg-popover px-0.5 shadow-lg',
            alignEnd ? 'right-0' : 'left-0',
          )}
        >
          <Input
            ref={ref}
            aria-label={label}
            aria-invalid={open.problem !== undefined || undefined}
            aria-busy={cell.loading || undefined}
            readOnly={cell.loading}
            inputMode={type === 'number' ? 'decimal' : undefined}
            autoComplete="off"
            spellCheck={false}
            value={cell.loading && open.draft === undefined ? '' : (value ?? '')}
            placeholder={cell.loading ? t(locale, 'ui.cell.loading') : value === null ? 'NULL' : PLACEHOLDERS[type]}
            className={cn('h-6 min-w-0 flex-1 bg-background px-2', type !== 'text' && 'font-mono', alignEnd && 'text-right')}
            onChange={(event) => onDraft(event.target.value)}
            onPaste={onPaste}
            onKeyDown={(event) => {
              if (keys(event) || event.key !== 'Enter' || isComposing(event)) return;
              event.preventDefault();
              onSave('stay');
            }}
          />
          {cell.loading && <Spinner size="sm" className="mr-1" />}
          {!cell.loading && open.editor.nullable && <NullButton locale={locale} onSave={onSave} />}
        </div>
      </PopoverAnchor>
      <Floating owner={owner} className="px-2 py-1">
        <Problem {...props} />
      </Floating>
    </Popover>
  );
}

function PanelEditor(props: CellEditorProps) {
  const { open, cell, locale, label, owner, onDraft, onSave, onCancel } = props;
  const keys = useEditorKeys(props);
  const ref = useAutoFocus(props);
  const json = open.editor.type === 'json';
  const value = (open.draft !== undefined ? open.draft : cell.value) ?? '';
  const onKeyDown = (event: KeyboardEvent) => {
    if (keys(event)) {
      event.stopPropagation();
    } else if (event.key === 'Enter' && !isComposing(event) && (isMod(event) || (!json && !cell.loading && !event.shiftKey))) {
      event.preventDefault();
      event.stopPropagation();
      onSave('stay');
    }
  };
  return (
    <Popover open>
      <PopoverAnchor className="absolute inset-0 rounded-sm ring-1 ring-ring ring-inset" />
      <Floating
        owner={owner}
        label={label}
        onEscape={onCancel}
        className="flex w-[26rem] max-w-[calc(100vw-16px)] flex-col gap-2 p-2"
      >
        {cell.loading ? (
          <div role="status" tabIndex={0} ref={ref} onKeyDown={onKeyDown} className="flex h-24 items-center justify-center gap-2 text-xs text-muted-foreground">
            <Spinner />
            {t(locale, 'ui.cell.loading')}
          </div>
        ) : json ? (
          // Before the editor itself: it would use Tab and Mod-Enter in its own way.
          <div onKeyDownCapture={onKeyDown}>
            <CodeEditor
              autoFocus
              aria-label={label}
              aria-invalid={open.problem !== undefined || undefined}
              language="json"
              value={value}
              placeholder={cell.value === null && open.draft === undefined ? 'NULL' : undefined}
              onChange={onDraft}
              className="h-56"
            />
          </div>
        ) : (
          <Textarea
            ref={ref}
            aria-label={label}
            value={value}
            placeholder={cell.value === null && open.draft === undefined ? 'NULL' : undefined}
            className="h-40 resize-y font-mono"
            onChange={(event) => onDraft(event.target.value)}
            onKeyDown={onKeyDown}
          />
        )}
        <Problem {...props} />
        <div className="flex items-center gap-1.5">
          {!cell.loading && open.editor.nullable && <NullButton locale={locale} onSave={onSave} />}
          <span className="ml-auto text-[10.5px] text-muted-foreground">{t(locale, json ? 'ui.cell.saveKeys' : 'ui.cell.saveKeysText')}</span>
          <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
            {t(locale, 'ui.cell.cancel')}
          </Button>
          <Button type="button" size="sm" disabled={cell.loading} onClick={() => onSave('stay')}>
            {t(locale, 'ui.cell.save')}
          </Button>
        </div>
      </Floating>
    </Popover>
  );
}

function ChoiceEditor(props: CellEditorProps) {
  const { open, cell, locale, label, owner, onDraft, onSave, onCancel } = props;
  const keys = useEditorKeys(props);
  const ref = useAutoFocus(props);
  const [id] = useState(() => `${owner}-choice-${open.session}`);
  const boolean = open.editor.type === 'boolean';
  const choices: Array<{ value: string | null; label: string }> = [
    ...(open.editor.nullable ? [{ value: null, label: 'NULL' }] : []),
    ...(boolean
      ? [
          { value: 'true', label: 'true' },
          { value: 'false', label: 'false' },
        ]
      : (open.editor.options ?? [])),
  ];
  const chosen = open.draft !== undefined ? open.draft : cell.value;
  const at = choices.findIndex((choice) =>
    boolean && chosen !== null && choice.value !== null
      ? booleanOf(choice.value) === booleanOf(chosen)
      : choice.value === chosen,
  );
  const highlight = (index: number) => {
    const choice = choices[Math.max(0, Math.min(choices.length - 1, index))];
    if (!choice) return;
    onDraft(choice.value);
    document.getElementById(`${id}-${choices.indexOf(choice)}`)?.scrollIntoView?.({ block: 'nearest' });
  };
  return (
    <Popover open>
      <PopoverAnchor className="absolute inset-0 rounded-sm ring-1 ring-ring ring-inset" />
      <Floating owner={owner} label={label} onEscape={onCancel} className="min-w-40 max-w-80 p-1">
        <div
          ref={ref}
          role="listbox"
          aria-label={label}
          aria-busy={cell.loading || undefined}
          aria-activedescendant={!cell.loading && at >= 0 ? `${id}-${at}` : undefined}
          tabIndex={0}
          className="max-h-64 overflow-y-auto focus:outline-none"
          onKeyDown={(event) => {
            event.stopPropagation();
            if (keys(event)) return;
            if (cell.loading) return;
            if (event.key === 'ArrowDown') highlight(at + 1);
            else if (event.key === 'ArrowUp') highlight(at < 0 ? choices.length - 1 : at - 1);
            else if (event.key === 'Home') highlight(0);
            else if (event.key === 'End') highlight(choices.length - 1);
            else if (event.key === 'Enter' || event.key === ' ') onSave('stay');
            else return;
            event.preventDefault();
          }}
        >
          {cell.loading ? (
            <div role="status" className="flex items-center gap-2 px-2 py-1.5 text-xs text-muted-foreground">
              <Spinner />
              {t(locale, 'ui.cell.loading')}
            </div>
          ) : (
            choices.map((choice, index) => (
              <div
                key={choice.value === null ? 'null' : `v:${choice.value}`}
                id={`${id}-${index}`}
                role="option"
                aria-selected={index === at}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => onSave('stay', choice.value)}
                className={cn(
                  'flex cursor-pointer items-center justify-between gap-3 rounded-md px-2.5 py-1.5 text-xs hover:bg-accent/60',
                  index === at && 'bg-accent text-accent-foreground',
                  choice.value === null && 'font-mono italic text-muted-foreground',
                )}
              >
                <span className="min-w-0 truncate">{choice.label}</span>
                <Check className={cn('h-3.5 w-3.5 shrink-0 text-primary', index !== at && 'invisible')} />
              </div>
            ))
          )}
        </div>
        <Problem {...props} />
      </Floating>
    </Popover>
  );
}

/** The editor of one cell, placed inside it. Its keys and clicks stay its own. */
export function CellEditor(props: CellEditorProps) {
  const { type } = props.open.editor;
  // A one-line field would silently drop the line breaks. It does not come back when the user removes them.
  const [lines, setLines] = useState(false);
  const text = props.open.draft !== undefined ? props.open.draft : props.cell.value;
  if (type === 'text' && !lines && text && /[\r\n]/.test(text)) setLines(true);
  const Editor =
    type === 'boolean' || type === 'select'
      ? ChoiceEditor
      : type === 'json' || type === 'multiline' || lines
        ? PanelEditor
        : InlineEditor;
  return (
    <div
      data-cell-editor={props.owner}
      className="contents"
      onClick={(event) => event.stopPropagation()}
      onDoubleClick={(event) => event.stopPropagation()}
      onMouseDown={(event) => event.stopPropagation()}
      onKeyDown={(event) => event.stopPropagation()}
    >
      <Editor {...props} />
    </div>
  );
}
