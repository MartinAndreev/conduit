import { useEffect, useRef } from 'react';
import { Compartment, EditorState, StateEffect, StateField, type Text } from '@codemirror/state';
import {
  crosshairCursor,
  drawSelection,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  hoverTooltip,
  keymap,
  lineNumbers,
  rectangularSelection,
  showTooltip,
  type Tooltip,
} from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { bracketMatching, foldGutter, indentOnInput, indentUnit } from '@codemirror/language';
import {
  autocompletion,
  closeBrackets,
  closeBracketsKeymap,
  type CompletionContext,
  type CompletionResult,
} from '@codemirror/autocomplete';
import { setDiagnostics, type Diagnostic as CMDiagnostic } from '@codemirror/lint';
import {
  highlightSelectionMatches,
  search,
  searchKeymap,
  selectNextOccurrence,
  selectSelectionMatches,
} from '@codemirror/search';
import { oneDark } from '@codemirror/theme-one-dark';
import { LanguageSlot } from '@/shared/lib/code-languages';
import { resolveEditorLanguage } from '../plugins/registry';
import { useEditorLanguage } from '../hooks/useEditorLanguage';
import { LanguageProblemNotice } from './LanguageProblemNotice';
import { buildDocCardDOM, buildSignatureHelpDOM } from '../lib/lspDocRenderer';
import { createConduitSearchPanel } from '../lib/searchPanel';
import { inlineRename, isRenaming, startInlineRename } from '../lib/inlineRename';
import {
  getCachedEditorTab,
  saveCachedEditorTab,
  type DocumentIndentMeta,
  type EditorCursorStats,
} from '../lib/editorCache';
import type {
  LSPCompletionItemDTO,
  LSPDiagnosticDTO,
  LSPHoverResultDTO,
  LSPLocationDTO,
  LSPRangeDTO,
  LSPSignatureHelpDTO,
  Locale,
} from '@/shared/api/types';

export interface CodeMirrorEditorProps {
  locale?: Locale;
  tabCacheScope?: string;
  filePath: string;
  language?: string;
  value: string;
  wordWrap: boolean;
  fontSize?: number;
  indentMeta?: DocumentIndentMeta;
  diagnostics: LSPDiagnosticDTO[];
  jumpTarget?: { path?: string; line: number; col: number; nonce: number } | null;
  onChange: (nextValue: string) => void;
  onSave: () => void;
  onCursorChange?: (stats: EditorCursorStats) => void;
  onChangeFontSize?: (next: number) => void;
  onFormat?: () => void;
  onCodeActions?: (range: LSPRangeDTO) => void;
  onReferences?: (line: number, character: number, content: string) => void;
  onRename?: (line: number, character: number, newName: string) => Promise<boolean>;
  onOpenGoToLine?: () => void;
  onOpenSymbols?: () => void;
  onNavigateBack?: () => void;
  onNavigateForward?: () => void;
  onComplete?: (line: number, character: number, content: string) => Promise<LSPCompletionItemDTO[]>;
  onDefinition?: (line: number, character: number, content: string) => Promise<void>;
  onOpenLocation?: (loc: LSPLocationDTO) => void;
  onHover?: (line: number, character: number, content: string) => Promise<LSPHoverResultDTO | null>;
  onSignatureHelp?: (line: number, character: number, content: string) => Promise<LSPSignatureHelpDTO | null>;
}

interface SignatureHelpTooltipState {
  pos: number;
  sig: LSPSignatureHelpDTO;
}

const setSignatureHelpEffect = StateEffect.define<SignatureHelpTooltipState | null>();

const signatureHelpField = StateField.define<SignatureHelpTooltipState | null>({
  create: () => null,
  update(value, tr) {
    for (const effect of tr.effects) {
      if (effect.is(setSignatureHelpEffect)) {
        return effect.value;
      }
    }
    if (value && tr.docChanged) {
      return {
        ...value,
        pos: tr.changes.mapPos(value.pos),
      };
    }
    return value;
  },
  provide: (field) =>
    showTooltip.compute([field], (state): Tooltip | null => {
      const active = state.field(field);
      if (!active) return null;
      return {
        pos: active.pos,
        above: false,
        strictSide: false,
        create: () => ({
          dom: buildSignatureHelpDOM(active.sig),
        }),
      };
    }),
});

const conduitEditorTheme = EditorView.theme(
  {
    '&': {
      height: '100%',
      backgroundColor: '#0c0e14',
      color: '#d7dce8',
      fontSize: '12px',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, Monaco, Consolas, monospace",
    },
    '.cm-scroller': {
      overflow: 'auto',
      lineHeight: '1.55',
      fontFamily: 'inherit',
    },
    '.cm-gutters': {
      backgroundColor: '#0e1118',
      color: '#5a6378',
      borderRight: '1px solid rgba(255,255,255,0.07)',
      paddingRight: '4px',
    },
    '.cm-activeLine': {
      backgroundColor: 'rgba(139, 92, 246, 0.08)',
    },
    '.cm-activeLineGutter': {
      backgroundColor: 'rgba(139, 92, 246, 0.14)',
      color: '#c4b5fd',
    },
    '.cm-tooltip': {
      backgroundColor: '#141822',
      border: '1px solid rgba(148,163,184,0.22)',
      borderRadius: '8px',
      boxShadow: '0 16px 40px rgba(0,0,0,0.62)',
      color: '#e2e8f0',
      overflow: 'hidden',
    },
    '.cm-tooltip.cm-tooltip-autocomplete': {
      overflow: 'visible',
    },
    '.cm-tooltip.cm-tooltip-autocomplete > ul': {
      maxHeight: '240px',
      minWidth: '240px',
      maxWidth: '460px',
      padding: '4px',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '11.5px',
    },
    '.cm-tooltip.cm-tooltip-autocomplete > ul > li': {
      borderRadius: '5px',
      padding: '3px 8px',
      display: 'flex',
      alignItems: 'center',
      gap: '6px',
    },
    '.cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]': {
      backgroundColor: 'rgba(139, 92, 246, 0.28)',
      color: '#f8fafc',
    },
    '.cm-completionLabel': {
      fontWeight: '500',
    },
    '.cm-completionDetail': {
      marginLeft: 'auto',
      paddingLeft: '14px',
      color: '#94a3b8',
      fontStyle: 'normal',
      fontSize: '10.5px',
      maxWidth: '220px',
      overflow: 'hidden',
      textOverflow: 'ellipsis',
      whiteSpace: 'nowrap',
    },
    '.cm-completionInfo': {
      backgroundColor: '#141822',
      border: '1px solid rgba(148,163,184,0.22)',
      borderRadius: '8px',
      padding: '0',
      minWidth: '280px',
      maxWidth: '420px',
      maxHeight: '280px',
      overflowY: 'auto',
      boxShadow: '0 16px 40px rgba(0,0,0,0.62)',
    },
    '.cm-tooltip-hover': {
      minWidth: '260px',
      maxWidth: '520px',
      maxHeight: '360px',
      overflowY: 'auto',
    },
    '.conduit-lsp-card': {
      fontFamily: "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Inter', system-ui, sans-serif",
      fontSize: '12px',
      lineHeight: '1.55',
      color: '#cbd5e1',
    },
    '.conduit-lsp-code-header': {
      backgroundColor: '#0d1018',
      borderBottom: '1px solid rgba(148,163,184,0.16)',
      padding: '8px 11px',
      maxHeight: '175px',
      overflow: 'auto',
    },
    '.conduit-lsp-code-header:last-child': {
      borderBottom: 'none',
    },
    '.conduit-lsp-code-block': {
      backgroundColor: '#0d1018',
      border: '1px solid rgba(148,163,184,0.15)',
      borderRadius: '6px',
      padding: '7px 9px',
      maxHeight: '160px',
      overflow: 'auto',
    },
    '.conduit-lsp-pre': {
      margin: '0',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '11.5px',
      lineHeight: '1.5',
      whiteSpace: 'pre',
      color: '#e2e8f0',
    },
    '.conduit-lsp-code-line': {
      minHeight: '1.5em',
    },
    '.conduit-lsp-divider': {
      height: '1px',
      backgroundColor: 'rgba(148,163,184,0.15)',
      width: '100%',
    },
    '.conduit-lsp-section': {
      padding: '8px 12px',
      display: 'flex',
      flexDirection: 'column',
      gap: '6px',
    },
    '.conduit-lsp-param-doc': {
      color: '#e2e8f0',
    },
    '.conduit-lsp-heading': {
      fontSize: '11.5px',
      fontWeight: '600',
      color: '#f1f5f9',
      letterSpacing: '0.01em',
    },
    '.conduit-lsp-paragraph': {
      margin: '0',
      wordBreak: 'break-word',
    },
    '.conduit-lsp-list': {
      margin: '0',
      paddingLeft: '16px',
      display: 'flex',
      flexDirection: 'column',
      gap: '3px',
    },
    '.conduit-lsp-inline-code': {
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '11px',
      backgroundColor: 'rgba(148,163,184,0.14)',
      color: '#e2e8f0',
      padding: '1px 4px',
      borderRadius: '4px',
    },
    '.conduit-lsp-strong': {
      fontWeight: '600',
      color: '#f8fafc',
    },
    '.conduit-lsp-link': {
      color: '#60a5fa',
      textDecoration: 'none',
      fontWeight: '500',
    },
    '.conduit-lsp-link:hover': {
      textDecoration: 'underline',
      color: '#93c5fd',
    },
    '.conduit-lsp-def-footer': {
      borderTop: '1px solid rgba(148,163,184,0.16)',
      backgroundColor: '#10141e',
      padding: '5px 8px',
    },
    '.conduit-lsp-def-btn': {
      display: 'flex',
      width: '100%',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: '12px',
      border: 'none',
      background: 'transparent',
      padding: '3px 4px',
      borderRadius: '5px',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '11px',
      color: '#60a5fa',
      cursor: 'pointer',
      textAlign: 'left',
    },
    '.conduit-lsp-def-btn:hover': {
      backgroundColor: 'rgba(96, 165, 250, 0.12)',
      color: '#93c5fd',
    },
    '.conduit-lsp-def-arrow': {
      flexShrink: '0',
      fontFamily: "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Inter', system-ui, sans-serif",
      fontSize: '10.5px',
      color: '#94a3b8',
    },
    '.conduit-lsp-sig-card': {
      minWidth: '240px',
      maxWidth: '480px',
    },
    '.conduit-lsp-sig-header': {
      display: 'flex',
      alignItems: 'flex-start',
      justifyContent: 'space-between',
      gap: '10px',
      backgroundColor: '#0d1018',
      borderBottom: '1px solid rgba(148,163,184,0.16)',
      padding: '8px 12px',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '12px',
      lineHeight: '1.45',
      color: '#e2e8f0',
    },
    '.conduit-lsp-sig-header:last-child': {
      borderBottom: 'none',
    },
    '.conduit-lsp-sig-label': {
      whiteSpace: 'pre-wrap',
      wordBreak: 'break-word',
    },
    '.conduit-lsp-sig-active-param': {
      color: '#60a5fa',
      fontWeight: '700',
    },
    '.conduit-lsp-sig-counter': {
      flexShrink: '0',
      fontSize: '10px',
      color: '#94a3b8',
      backgroundColor: 'rgba(148,163,184,0.12)',
      borderRadius: '4px',
      padding: '1px 5px',
      marginTop: '1px',
    },
    '.conduit-lsp-sig-body': {
      maxHeight: '220px',
      overflowY: 'auto',
    },
    /* Orca / VS Code icon-first Find & Replace panel (⌘F) */
    '.cm-panels': {
      backgroundColor: '#141822',
      color: '#e2e8f0',
      fontFamily: "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Inter', system-ui, sans-serif",
      zIndex: '20',
    },
    '.cm-panels.cm-panels-top': {
      borderBottom: '1px solid rgba(148,163,184,0.18)',
      boxShadow: '0 8px 24px rgba(0,0,0,0.34)',
    },
    '.conduit-search-panel': {
      display: 'flex',
      flexDirection: 'column',
      gap: '6px',
      padding: '6px 10px',
      backgroundColor: '#141822',
    },
    '.conduit-search-row': {
      display: 'flex',
      alignItems: 'center',
      gap: '4px',
    },
    '.conduit-search-spacer': {
      width: '24px',
      flexShrink: '0',
    },
    '.conduit-search-input-wrap': {
      display: 'flex',
      alignItems: 'center',
      gap: '2px',
      backgroundColor: '#0d1018',
      border: '1px solid #262f3e',
      borderRadius: '6px',
      padding: '2px 4px 2px 8px',
      width: '260px',
      transition: 'border-color 120ms ease, box-shadow 120ms ease',
    },
    '.conduit-search-input-wrap:focus-within': {
      borderColor: '#8b52f5',
      boxShadow: '0 0 0 1px rgba(139, 82, 245, 0.5)',
    },
    '.conduit-search-input': {
      flex: '1',
      minWidth: '0',
      backgroundColor: 'transparent',
      border: 'none',
      outline: 'none',
      color: '#eceef3',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '11.5px',
      lineHeight: '20px',
      padding: '0',
    },
    '.conduit-search-input::placeholder': {
      color: '#64748b',
    },
    '.conduit-search-toggles': {
      display: 'flex',
      alignItems: 'center',
      gap: '2px',
      flexShrink: '0',
    },
    '.conduit-search-icon-btn': {
      display: 'inline-flex',
      alignItems: 'center',
      justifyContent: 'center',
      width: '24px',
      height: '24px',
      borderRadius: '5px',
      border: '1px solid transparent',
      backgroundColor: 'transparent',
      color: '#94a3b8',
      cursor: 'pointer',
      padding: '0',
      flexShrink: '0',
      transition: 'background-color 110ms ease, color 110ms ease, border-color 110ms ease',
    },
    '.conduit-search-icon-btn:hover': {
      backgroundColor: '#222a38',
      color: '#f8fafc',
    },
    '.conduit-search-toggle-btn': {
      width: '22px',
      height: '20px',
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '10.5px',
      fontWeight: '600',
      letterSpacing: '-0.02em',
    },
    '.conduit-search-word-btn': {
      textDecoration: 'underline',
      textUnderlineOffset: '2px',
    },
    '.conduit-search-toggle-btn.is-active': {
      backgroundColor: 'rgba(139, 82, 245, 0.24)',
      borderColor: 'rgba(139, 82, 245, 0.6)',
      color: '#e9d5ff',
    },
    '.conduit-search-chevron svg': {
      transition: 'transform 130ms ease',
    },
    '.conduit-search-chevron.is-expanded svg': {
      transform: 'rotate(90deg)',
    },
    '.conduit-search-count': {
      fontFamily: "'JetBrains Mono', 'SF Mono', Menlo, monospace",
      fontSize: '10.5px',
      color: '#8b98ac',
      minWidth: '48px',
      textAlign: 'center',
      padding: '0 4px',
      userSelect: 'none',
    },
    '.conduit-search-count.is-empty': {
      color: '#fda4af',
    },
    '.conduit-search-close': {
      marginLeft: 'auto',
    },
    '.cm-searchMatch': {
      backgroundColor: 'rgba(245, 185, 66, 0.24)',
      outline: '1px solid rgba(245, 185, 66, 0.45)',
      borderRadius: '2px',
    },
    '.cm-searchMatch.cm-searchMatch-selected': {
      backgroundColor: 'rgba(139, 82, 245, 0.42)',
      outline: '1px solid rgba(196, 181, 253, 0.85)',
    },
    '.cm-selectionMatch': {
      backgroundColor: 'rgba(96, 165, 250, 0.2)',
      borderRadius: '2px',
    },
  },
  { dark: true },
);

function mapLspKindToCMType(kind?: number): string {
  switch (kind) {
    case 2:
    case 3:
    case 4:
      return 'function';
    case 5:
    case 6:
      return 'variable';
    case 7:
    case 8:
    case 22:
      return 'class';
    case 9:
      return 'namespace';
    case 14:
      return 'keyword';
    case 21:
      return 'constant';
    default:
      return 'property';
  }
}

/**
 * Scans backwards from cursor `pos` (up to 400 chars) to detect whether the cursor
 * is currently inside an active function call `fn(...)`. Returns the offset of the
 * opening `(` if found, otherwise null.
 */
function findEnclosingCallOpenParen(doc: Text, pos: number): number | null {
  const start = Math.max(0, pos - 400);
  const snippet = doc.sliceString(start, pos);
  let depth = 0;
  let inSingle = false;
  let inDouble = false;
  let inBacktick = false;

  for (let i = snippet.length - 1; i >= 0; i--) {
    const ch = snippet[i];
    const prev = i > 0 ? snippet[i - 1] : '';
    if (ch === "'" && !inDouble && !inBacktick && prev !== '\\') {
      inSingle = !inSingle;
      continue;
    }
    if (ch === '"' && !inSingle && !inBacktick && prev !== '\\') {
      inDouble = !inDouble;
      continue;
    }
    if (ch === '`' && !inSingle && !inDouble) {
      inBacktick = !inBacktick;
      continue;
    }
    if (inSingle || inDouble || inBacktick) continue;

    if (ch === ')') {
      depth++;
    } else if (ch === '(') {
      if (depth === 0) {
        return start + i;
      }
      depth--;
    }
  }
  return null;
}

function computeCursorStats(state: EditorState): EditorCursorStats {
  const main = state.selection.main;
  const lineObj = state.doc.lineAt(main.head);
  let selectedChars = 0;
  for (const r of state.selection.ranges) {
    selectedChars += Math.abs(r.to - r.from);
  }
  return {
    line: lineObj.number,
    col: main.head - lineObj.from + 1,
    selectedChars,
    cursorCount: state.selection.ranges.length,
  };
}

function buildFontSizeExtension(size: number) {
  return EditorView.theme({
    '&': { fontSize: `${size}px` },
  });
}

function buildIndentExtensions(meta: DocumentIndentMeta) {
  const unit = meta.indentMode === 'tabs' ? '\t' : ' '.repeat(meta.tabSize);
  return [EditorState.tabSize.of(meta.tabSize), indentUnit.of(unit)];
}

/** CodeMirror keeps text with LF. A file with the line ends of Windows gets them back in `onChange`. */
function withLF(text: string): string {
  return text.replace(/\r\n?/g, '\n');
}

export function CodeMirrorEditor({
  locale = 'en',
  tabCacheScope = 'default',
  filePath,
  language,
  value,
  wordWrap,
  fontSize = 12,
  indentMeta = { indentMode: 'spaces', tabSize: 2, eol: 'LF' },
  diagnostics,
  jumpTarget,
  onChange,
  onSave,
  onCursorChange,
  onChangeFontSize,
  onFormat,
  onCodeActions,
  onReferences,
  onRename,
  onOpenGoToLine,
  onOpenSymbols,
  onNavigateBack,
  onNavigateForward,
  onComplete,
  onDefinition,
  onOpenLocation,
  onHover,
  onSignatureHelp,
}: CodeMirrorEditorProps) {
  const hostRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const wrapCompRef = useRef(new Compartment());
  const fontSizeCompRef = useRef(new Compartment());
  const indentCompRef = useRef(new Compartment());
  const languageSlotRef = useRef(new LanguageSlot());
  const fontSizeRef = useRef(fontSize);
  fontSizeRef.current = fontSize;
  const eolRef = useRef('\n');
  eolRef.current = value.includes('\r\n') ? '\r\n' : '\n';

  const callbacksRef = useRef({
    onChange,
    onSave,
    onCursorChange,
    onChangeFontSize,
    onFormat,
    onCodeActions,
    onReferences,
    onRename,
    onOpenGoToLine,
    onOpenSymbols,
    onNavigateBack,
    onNavigateForward,
    onComplete,
    onDefinition,
    onOpenLocation,
    onHover,
    onSignatureHelp,
  });
  callbacksRef.current = {
    onChange,
    onSave,
    onCursorChange,
    onChangeFontSize,
    onFormat,
    onCodeActions,
    onReferences,
    onRename,
    onOpenGoToLine,
    onOpenSymbols,
    onNavigateBack,
    onNavigateForward,
    onComplete,
    onDefinition,
    onOpenLocation,
    onHover,
    onSignatureHelp,
  };

  // Mount CodeMirror 6 when switching files/languages, restoring cached EditorState + scroll if available.
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;

    let sigReqSeq = 0;
    let sigTimer: ReturnType<typeof setTimeout> | null = null;
    let disposed = false;

    const clearSigHelp = (view: EditorView) => {
      if (sigTimer) {
        clearTimeout(sigTimer);
        sigTimer = null;
      }
      sigReqSeq++;
      if (view.state.field(signatureHelpField, false) !== null) {
        view.dispatch({ effects: setSignatureHelpEffect.of(null) });
      }
    };

    const fetchSigHelp = (view: EditorView, anchorPos?: number) => {
      const fn = callbacksRef.current.onSignatureHelp;
      if (!fn) return false;
      const pos = view.state.selection.main.head;
      const lineObj = view.state.doc.lineAt(pos);
      const reqID = ++sigReqSeq;
      const tooltipAnchor = anchorPos ?? pos;

      void fn(lineObj.number - 1, pos - lineObj.from, view.state.doc.toString()).then((sig) => {
        if (disposed || reqID !== sigReqSeq || viewRef.current !== view) return;
        if (!sig || !sig.label) {
          if (view.state.field(signatureHelpField, false) !== null) {
            view.dispatch({ effects: setSignatureHelpEffect.of(null) });
          }
          return;
        }
        const safePos = Math.min(view.state.doc.length, Math.max(0, tooltipAnchor));
        view.dispatch({
          effects: setSignatureHelpEffect.of({ pos: safePos, sig }),
        });
      });
      return true;
    };

    const scheduleSigHelp = (view: EditorView, anchorPos: number, delayMs: number) => {
      if (sigTimer) clearTimeout(sigTimer);
      if (delayMs === 0) {
        fetchSigHelp(view, anchorPos);
        return;
      }
      sigTimer = setTimeout(() => {
        sigTimer = null;
        if (!disposed && viewRef.current === view) {
          fetchSigHelp(view, anchorPos);
        }
      }, delayMs);
    };

    const lspCompletionSource = async (ctx: CompletionContext): Promise<CompletionResult | null> => {
      const fn = callbacksRef.current.onComplete;
      if (!fn) return null;
      const word = ctx.matchBefore(/[\w$]+/);
      if (!word && !ctx.explicit) {
        const before = ctx.state.doc.sliceString(Math.max(0, ctx.pos - 1), ctx.pos);
        if (before !== '.') return null;
      }
      const lineObj = ctx.state.doc.lineAt(ctx.pos);
      const items = await fn(lineObj.number - 1, ctx.pos - lineObj.from, ctx.state.doc.toString());
      if (!items.length) return null;
      return {
        from: word ? word.from : ctx.pos,
        options: items.map((it) => ({
          label: it.label,
          type: mapLspKindToCMType(it.kind),
          detail: it.detail,
          info:
            it.detail || it.documentation
              ? () => buildDocCardDOM(it.detail || it.label, it.documentation || '', language || '')
              : undefined,
          apply: it.insert_text || it.label,
        })),
      };
    };

    const lspHoverExtension = hoverTooltip(
      async (view, pos) => {
        const fn = callbacksRef.current.onHover;
        if (!fn || isRenaming(view)) return null;
        const lineObj = view.state.doc.lineAt(pos);
        const result = await fn(lineObj.number - 1, pos - lineObj.from, view.state.doc.toString());
        if (!result || !result.contents || isRenaming(view)) return null;
        return {
          pos,
          above: true,
          create: () => ({
            dom: buildDocCardDOM('', result.contents, language || '', {
              definition: result.definition,
              onOpenDefinition: (loc) => callbacksRef.current.onOpenLocation?.(loc),
            }),
          }),
        };
      },
      { hoverTime: 240 },
    );

    const triggerDefinition = (view: EditorView) => {
      const fn = callbacksRef.current.onDefinition;
      if (!fn) return false;
      const pos = view.state.selection.main.head;
      const lineObj = view.state.doc.lineAt(pos);
      void fn(lineObj.number - 1, pos - lineObj.from, view.state.doc.toString());
      return true;
    };

    const triggerReferences = (view: EditorView) => {
      const fn = callbacksRef.current.onReferences;
      if (!fn) return false;
      const pos = view.state.selection.main.head;
      const lineObj = view.state.doc.lineAt(pos);
      fn(lineObj.number - 1, pos - lineObj.from, view.state.doc.toString());
      return true;
    };

    const triggerCodeActions = (view: EditorView) => {
      const fn = callbacksRef.current.onCodeActions;
      if (!fn) return false;
      const main = view.state.selection.main;
      const startLine = view.state.doc.lineAt(main.from);
      const endLine = view.state.doc.lineAt(main.to);
      fn({
        start: { line: startLine.number - 1, character: main.from - startLine.from },
        end: { line: endLine.number - 1, character: main.to - endLine.from },
      });
      return true;
    };

    const triggerRename = (view: EditorView) => {
      if (!callbacksRef.current.onRename) return false;
      startInlineRename(view, (...args) => callbacksRef.current.onRename?.(...args) ?? Promise.resolve(false));
      return true;
    };

    const cached = getCachedEditorTab(tabCacheScope, filePath);
    const state =
      cached && cached.state.doc.toString() === withLF(value)
        ? cached.state
        : EditorState.create({
            doc: value,
            extensions: [
              EditorState.allowMultipleSelections.of(true),
              lineNumbers(),
              highlightActiveLineGutter(),
              highlightActiveLine(),
              history(),
              foldGutter(),
              drawSelection(),
              rectangularSelection(),
              crosshairCursor(),
              indentOnInput(),
              bracketMatching(),
              closeBrackets(),
              highlightSelectionMatches(),
              oneDark,
              conduitEditorTheme,
              search({ top: true, createPanel: createConduitSearchPanel }),
              signatureHelpField,
              inlineRename,
              wrapCompRef.current.of(wordWrap ? EditorView.lineWrapping : []),
              fontSizeCompRef.current.of(buildFontSizeExtension(fontSize)),
              indentCompRef.current.of(buildIndentExtensions(indentMeta)),
              languageSlotRef.current.start(resolveEditorLanguage(language, filePath)),
              autocompletion({
                override: [lspCompletionSource],
                icons: true,
              }),
              lspHoverExtension,
              keymap.of([
                {
                  key: 'Mod-s',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onSave();
                    return true;
                  },
                },
                {
                  key: 'Mod-d',
                  preventDefault: true,
                  run: selectNextOccurrence,
                },
                {
                  key: 'Mod-Shift-l',
                  preventDefault: true,
                  run: selectSelectionMatches,
                },
                {
                  key: 'Shift-Alt-f',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onFormat?.();
                    return true;
                  },
                },
                {
                  key: 'Mod-.',
                  preventDefault: true,
                  run: triggerCodeActions,
                },
                {
                  key: 'F12',
                  preventDefault: true,
                  run: triggerDefinition,
                },
                {
                  key: 'Shift-F12',
                  preventDefault: true,
                  run: triggerReferences,
                },
                {
                  key: 'F2',
                  preventDefault: true,
                  run: triggerRename,
                },
                {
                  key: 'Ctrl-g',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onOpenGoToLine?.();
                    return true;
                  },
                },
                {
                  key: 'Mod-Shift-o',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onOpenSymbols?.();
                    return true;
                  },
                },
                {
                  key: 'Ctrl--',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onNavigateBack?.();
                    return true;
                  },
                },
                {
                  key: 'Ctrl-Shift--',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onNavigateForward?.();
                    return true;
                  },
                },
                {
                  key: 'Mod-=',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onChangeFontSize?.(Math.min(22, fontSizeRef.current + 1));
                    return true;
                  },
                },
                {
                  key: 'Mod--',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onChangeFontSize?.(Math.max(10, fontSizeRef.current - 1));
                    return true;
                  },
                },
                {
                  key: 'Mod-0',
                  preventDefault: true,
                  run: () => {
                    callbacksRef.current.onChangeFontSize?.(12);
                    return true;
                  },
                },
                {
                  key: 'Mod-Shift-Space',
                  preventDefault: true,
                  run: (view) => {
                    const pos = view.state.selection.main.head;
                    const openPos = findEnclosingCallOpenParen(view.state.doc, pos);
                    return fetchSigHelp(view, openPos ?? pos);
                  },
                },
                {
                  key: 'Escape',
                  run: (view) => {
                    if (view.state.field(signatureHelpField, false) !== null) {
                      clearSigHelp(view);
                      return true;
                    }
                    return false;
                  },
                },
                ...closeBracketsKeymap,
                indentWithTab,
                ...searchKeymap,
                ...defaultKeymap,
                ...historyKeymap,
              ]),
              EditorView.domEventHandlers({
                mousedown: (event, view) => {
                  if (!(event.metaKey || event.ctrlKey)) return false;
                  const pos = view.posAtCoords({ x: event.clientX, y: event.clientY });
                  if (pos == null) return false;
                  const fn = callbacksRef.current.onDefinition;
                  if (!fn) return false;
                  event.preventDefault();
                  const lineObj = view.state.doc.lineAt(pos);
                  void fn(lineObj.number - 1, pos - lineObj.from, view.state.doc.toString());
                  return true;
                },
              }),
              EditorView.updateListener.of((update) => {
                if (update.docChanged) {
                  callbacksRef.current.onChange(update.state.doc.sliceString(0, undefined, eolRef.current));
                }

                if (update.docChanged || update.selectionSet) {
                  callbacksRef.current.onCursorChange?.(computeCursorStats(update.state));
                  const pos = update.state.selection.main.head;
                  const ch = pos > 0 ? update.state.doc.sliceString(pos - 1, pos) : '';
                  if (update.docChanged && (ch === '(' || ch === ',')) {
                    const openPos = findEnclosingCallOpenParen(update.state.doc, pos);
                    scheduleSigHelp(update.view, openPos ?? pos, 0);
                  } else if (update.docChanged && ch === ')') {
                    const stillInside = findEnclosingCallOpenParen(update.state.doc, pos);
                    if (stillInside === null) {
                      clearSigHelp(update.view);
                    } else {
                      scheduleSigHelp(update.view, stillInside, 120);
                    }
                  } else {
                    const openPos = findEnclosingCallOpenParen(update.state.doc, pos);
                    if (openPos !== null) {
                      scheduleSigHelp(update.view, openPos, 160);
                    } else if (update.state.field(signatureHelpField, false) !== null) {
                      clearSigHelp(update.view);
                    }
                  }
                }
              }),
            ],
          });

    const view = new EditorView({ state, parent: host });
    viewRef.current = view;
    callbacksRef.current.onCursorChange?.(computeCursorStats(view.state));

    // Restore scroll coordinates when returning to a previously open tab.
    if (cached && cached.state === state) {
      requestAnimationFrame(() => {
        if (!disposed && viewRef.current === view) {
          view.scrollDOM.scrollTop = cached.scrollTop;
          view.scrollDOM.scrollLeft = cached.scrollLeft;
        }
      });
    }

    return () => {
      disposed = true;
      if (sigTimer) clearTimeout(sigTimer);
      if (filePath) {
        saveCachedEditorTab(
          tabCacheScope,
          filePath,
          view.state,
          view.scrollDOM.scrollTop,
          view.scrollDOM.scrollLeft,
        );
      }
      view.destroy();
      viewRef.current = null;
    };
    // Intentionally recreate view only when switching file/language/scope.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tabCacheScope, filePath, language]);

  const { problem, languageName, dismissProblem } = useEditorLanguage(viewRef, languageSlotRef, filePath, language);

  // Keep external value reloads in sync without clobbering user typing.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    const current = view.state.doc.toString();
    if (current !== withLF(value)) {
      // The cursor stays on its line and column, otherwise it goes to the end of the file.
      const next = view.state.toText(value);
      const head = view.state.selection.main.head;
      const line = view.state.doc.lineAt(head);
      const nextLine = next.line(Math.min(line.number, next.lines));
      view.dispatch({
        changes: { from: 0, to: current.length, insert: next },
        selection: { anchor: Math.min(nextLine.from + head - line.from, nextLine.to) },
      });
    }
  }, [value]);

  // Dynamically toggle line wrapping via Compartment without resetting state.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    view.dispatch({
      effects: wrapCompRef.current.reconfigure(wordWrap ? EditorView.lineWrapping : []),
    });
  }, [wordWrap]);

  // Dynamically update font size via Compartment.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    view.dispatch({
      effects: fontSizeCompRef.current.reconfigure(buildFontSizeExtension(fontSize)),
    });
  }, [fontSize]);

  // Dynamically update indentation settings via Compartment.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    view.dispatch({
      effects: indentCompRef.current.reconfigure(buildIndentExtensions(indentMeta)),
    });
  }, [indentMeta.indentMode, indentMeta.tabSize]);

  // Apply live LSP diagnostics into CodeMirror's lint layer.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    const doc = view.state.doc;
    const cmDiags: CMDiagnostic[] = [];
    for (const d of diagnostics) {
      const startLineNo = Math.min(doc.lines, Math.max(1, (d.range?.start?.line ?? 0) + 1));
      const endLineNo = Math.min(doc.lines, Math.max(startLineNo, (d.range?.end?.line ?? startLineNo - 1) + 1));
      const startLine = doc.line(startLineNo);
      const endLine = doc.line(endLineNo);
      const from = Math.min(startLine.to, startLine.from + Math.max(0, d.range?.start?.character ?? 0));
      let to = Math.min(endLine.to, endLine.from + Math.max(0, d.range?.end?.character ?? 0));
      if (to <= from) to = Math.min(doc.length, from + 1);
      cmDiags.push({
        from,
        to,
        severity: d.severity === 1 ? 'error' : d.severity === 2 ? 'warning' : 'info',
        source: d.source,
        message: d.message,
      });
    }
    view.dispatch(setDiagnostics(view.state, cmDiags));
  }, [diagnostics]);

  // Smoothly scroll & position cursor on search match, diagnostic click, or go-to-definition.
  useEffect(() => {
    const view = viewRef.current;
    if (!view || !jumpTarget) return;
    if (jumpTarget.path && jumpTarget.path !== filePath) return;
    const doc = view.state.doc;
    const lineNo = Math.min(doc.lines, Math.max(1, jumpTarget.line));
    const lineObj = doc.line(lineNo);
    const pos = Math.min(lineObj.to, lineObj.from + Math.max(0, jumpTarget.col - 1));
    view.dispatch({
      selection: { anchor: pos },
      scrollIntoView: true,
    });
    view.focus();
  }, [filePath, jumpTarget]);

  return (
    <div className="flex h-full w-full flex-col overflow-hidden">
      <div ref={hostRef} aria-label="CodeMirror editor" className="min-h-0 flex-1 overflow-hidden" />
      {problem && (
        <LanguageProblemNotice
          locale={locale}
          languageName={languageName}
          problem={problem}
          onDismiss={dismissProblem}
        />
      )}
    </div>
  );
}
