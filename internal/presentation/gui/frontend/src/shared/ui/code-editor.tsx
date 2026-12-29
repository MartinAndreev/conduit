import { useContext, useEffect, useRef } from 'react';
import { Annotation, Compartment, EditorState, type Extension } from '@codemirror/state';
import { drawSelection, EditorView, keymap, lineNumbers, placeholder as placeholderText } from '@codemirror/view';
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands';
import { bracketMatching, indentOnInput, syntaxHighlighting } from '@codemirror/language';
import { autocompletion, closeCompletion, completionStatus } from '@codemirror/autocomplete';
import { oneDarkHighlightStyle } from '@codemirror/theme-one-dark';
import { findCodeLanguage, LanguageSlot } from '@/shared/lib/code-languages';
import { cn } from '@/shared/lib/utils';
import { FieldContext, useFieldControl } from './field-context';

const theme = EditorView.theme(
  {
    '&': { height: '100%', color: 'var(--foreground)', fontSize: '12px' },
    '&.cm-focused': { outline: 'none' },
    '.cm-scroller': { overflow: 'auto', lineHeight: '1.55', fontFamily: 'var(--font-mono)' },
    '.cm-content': { caretColor: 'var(--foreground)' },
    '.cm-cursor': { borderLeftColor: 'var(--foreground)' },
    '.cm-placeholder': { color: 'var(--muted-foreground)' },
    '.cm-gutters': { backgroundColor: 'transparent', color: 'var(--muted-foreground)', border: 'none', opacity: '0.7' },
    '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground': {
      backgroundColor: 'color-mix(in srgb, var(--primary) 35%, transparent)',
    },
    '&.cm-focused .cm-matchingBracket': {
      backgroundColor: 'color-mix(in srgb, var(--primary) 30%, transparent)',
      outline: 'none',
    },
    '.cm-tooltip': {
      backgroundColor: 'var(--popover)',
      border: '1px solid var(--border)',
      borderRadius: '8px',
      color: 'var(--popover-foreground)',
      overflow: 'hidden',
    },
    '.cm-tooltip.cm-tooltip-autocomplete > ul': { fontFamily: 'var(--font-mono)', fontSize: '11px', padding: '4px' },
    '.cm-tooltip.cm-tooltip-autocomplete > ul > li': { borderRadius: '5px', padding: '3px 8px' },
    '.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]': {
      backgroundColor: 'var(--accent)',
      color: 'var(--accent-foreground)',
    },
  },
  { dark: true },
);

// Marks a change that came from the `value` prop, so that it is not reported back.
const fromProps = Annotation.define<boolean>();

export interface CodeEditorProps {
  value: string;
  onChange?: (value: string) => void;
  /** The name of a language, like "sql" or "toml". */
  language?: string;
  /** More CodeMirror extensions, like `sql({ schema })`. Keep the same array between renders. */
  extensions?: Extension[];
  /** Cmd/Ctrl + Enter, for example to run a query. */
  onSubmit?: (value: string) => void;
  readOnly?: boolean;
  lineNumbers?: boolean;
  placeholder?: string;
  id?: string;
  'aria-label'?: string;
  'aria-describedby'?: string;
  /** Set the height here, or leave it to grow with the text. */
  className?: string;
}

const NO_EXTENSIONS: Extension[] = [];

/**
 * An editor for a piece of code that is not a file, like a query. Tab leaves it, as in any other field.
 * For files, with a language server and search, use `CodeMirrorEditor` from the editor feature.
 */
export function CodeEditor({
  value,
  onChange,
  language,
  extensions = NO_EXTENSIONS,
  onSubmit,
  readOnly = false,
  lineNumbers: showLineNumbers = false,
  placeholder,
  className,
  ...control
}: CodeEditorProps) {
  const host = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const settings = useRef(new Compartment());
  const languageSlot = useRef(new LanguageSlot());
  const callbacks = useRef({ onChange, onSubmit });
  callbacks.current = { onChange, onSubmit };

  const field = useContext(FieldContext);
  const attributes = { ...control, ...useFieldControl(control) };
  const attributesKey = JSON.stringify({
    ...attributes,
    'aria-labelledby': control['aria-label'] ? undefined : field?.labelId,
    'aria-readonly': readOnly || undefined,
  });

  const currentSettings = (): Extension => [
    extensions,
    showLineNumbers ? lineNumbers() : [],
    placeholder ? placeholderText(placeholder) : [],
    EditorState.readOnly.of(readOnly),
    EditorView.contentAttributes.of(
      Object.fromEntries(Object.entries(JSON.parse(attributesKey)).map(([name, text]) => [name, String(text)])),
    ),
  ];

  useEffect(() => {
    if (!host.current) return;
    const view = new EditorView({
      parent: host.current,
      state: EditorState.create({
        doc: value,
        extensions: [
          keymap.of([
            {
              key: 'Mod-Enter',
              run: (current) => {
                if (!callbacks.current.onSubmit) return false;
                callbacks.current.onSubmit(current.state.doc.toString());
                return true;
              },
            },
          ]),
          languageSlot.current.start(findCodeLanguage(language)),
          settings.current.of(currentSettings()),
          history(),
          drawSelection(),
          indentOnInput(),
          bracketMatching(),
          autocompletion({ icons: false }),
          syntaxHighlighting(oneDarkHighlightStyle),
          theme,
          EditorView.lineWrapping,
          keymap.of([...defaultKeymap, ...historyKeymap]),
          EditorView.updateListener.of((update) => {
            if (update.docChanged && !update.transactions.some((tr) => tr.annotation(fromProps))) {
              callbacks.current.onChange?.(update.state.doc.toString());
            }
          }),
        ],
      }),
    });
    viewRef.current = view;

    // A dialog listens on the document before the editor does, and would close with the suggestions.
    const onEscape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || !view.hasFocus || completionStatus(view.state) === null) return;
      closeCompletion(view);
      event.preventDefault();
      event.stopPropagation();
    };
    window.addEventListener('keydown', onEscape, true);

    return () => {
      window.removeEventListener('keydown', onEscape, true);
      view.destroy();
      viewRef.current = null;
    };
    // The editor is made once; the effects below keep it up to date.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    viewRef.current?.dispatch({ effects: settings.current.reconfigure(currentSettings()) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [extensions, showLineNumbers, placeholder, readOnly, attributesKey]);

  useEffect(() => {
    if (viewRef.current) languageSlot.current.show(viewRef.current, findCodeLanguage(language));
  }, [language]);

  useEffect(() => {
    const view = viewRef.current;
    if (!view || view.state.doc.toString() === value) return;
    view.dispatch({
      changes: { from: 0, to: view.state.doc.length, insert: value },
      annotations: fromProps.of(true),
    });
  }, [value]);

  return (
    <div
      ref={host}
      className={cn(
        'min-h-16 w-full overflow-hidden rounded-md border border-input bg-background transition-colors focus-within:border-primary has-aria-invalid:border-destructive',
        className,
      )}
    />
  );
}
