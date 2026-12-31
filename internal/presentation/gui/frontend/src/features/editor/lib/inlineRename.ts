import { StateEffect, StateField, type Extension } from '@codemirror/state';
import { closeHoverTooltips, Decoration, EditorView, WidgetType } from '@codemirror/view';

/** Does the rename. With `false` nothing was renamed and the field stays open. */
export type RenameHandler = (newName: string) => Promise<boolean>;

interface ActiveRename {
  from: number;
  to: number;
  name: string;
  rename: RenameHandler;
}

const setRename = StateEffect.define<ActiveRename | null>();

/** A field in place of the name in the code. Enter renames, Escape or a click elsewhere cancels. */
class RenameWidget extends WidgetType {
  constructor(private readonly active: ActiveRename) {
    super();
  }

  eq(other: RenameWidget) {
    return other.active === this.active;
  }

  ignoreEvent() {
    return true;
  }

  toDOM(view: EditorView) {
    const { name, rename } = this.active;
    const input = document.createElement('input');
    input.className = 'conduit-rename-input';
    input.value = name;
    input.spellcheck = false;
    input.setAttribute('aria-label', `New name of ${name}`);
    input.title = 'Enter to rename, Esc to cancel';
    const fit = () => (input.style.width = `${Math.max(input.value.length, 3) + 1}ch`);
    fit();
    input.addEventListener('input', fit);

    const close = (focusEditor: boolean) => {
      if (view.state.field(renameField, false) !== this.active) return;
      view.dispatch({ effects: setRename.of(null) });
      if (focusEditor) view.focus();
    };

    input.addEventListener('keydown', (event) => {
      if (event.isComposing || (event.key !== 'Enter' && event.key !== 'Escape')) return;
      event.preventDefault();
      event.stopPropagation();
      if (input.readOnly) return;
      const next = input.value.trim();
      if (event.key === 'Escape' || !next || next === name) return close(true);
      input.readOnly = true;
      void rename(next).then((renamed) => {
        input.readOnly = false;
        if (!renamed) return input.focus();
        close(false);
        view.focus();
      });
    });
    // Another window in front also takes the focus, but then the field is still the active element.
    input.addEventListener('blur', () => {
      if (!input.readOnly && document.activeElement !== input) close(false);
    });
    requestAnimationFrame(() => {
      input.focus();
      input.select();
    });
    return input;
  }
}

const renameField = StateField.define<ActiveRename | null>({
  create: () => null,
  update(value, tr) {
    for (const effect of tr.effects) if (effect.is(setRename)) return effect.value;
    return tr.docChanged ? null : value;
  },
  provide: (field) =>
    EditorView.decorations.from(field, (active) =>
      active
        ? Decoration.set(Decoration.replace({ widget: new RenameWidget(active) }).range(active.from, active.to))
        : Decoration.none,
    ),
});

export function isRenaming(view: EditorView): boolean {
  return Boolean(view.state.field(renameField, false));
}

/** Opens the field on the name at the cursor. False when there is no name. */
export function startInlineRename(
  view: EditorView,
  rename: (line: number, character: number, newName: string) => Promise<boolean>,
): boolean {
  const word = view.state.wordAt(view.state.selection.main.head);
  if (!word) return false;
  const line = view.state.doc.lineAt(word.from);
  view.dispatch({
    effects: [
      closeHoverTooltips,
      setRename.of({
        from: word.from,
        to: word.to,
        name: view.state.sliceDoc(word.from, word.to),
        rename: (newName) => rename(line.number - 1, word.from - line.from, newName),
      }),
    ],
  });
  return true;
}

export const inlineRename: Extension = [
  renameField,
  EditorView.theme({
    '.conduit-rename-input': {
      font: 'inherit',
      color: '#e8ecf7',
      backgroundColor: '#1a1f2e',
      border: '1px solid #8b5cf6',
      borderRadius: '4px',
      outline: 'none',
      padding: '0 3px',
      margin: '0 -4px',
      maxWidth: '60ch',
    },
    '.cm-content .conduit-rename-input:focus::selection': { backgroundColor: '#5b3fb0 !important' },
    '.conduit-rename-input:read-only': { opacity: '0.6' },
  }),
];
