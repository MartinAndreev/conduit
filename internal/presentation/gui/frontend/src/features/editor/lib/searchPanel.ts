import {
  closeSearchPanel,
  findNext,
  findPrevious,
  getSearchQuery,
  replaceAll,
  replaceNext,
  SearchQuery,
  selectMatches,
  setSearchQuery,
} from '@codemirror/search';
import type { EditorView, Panel, ViewUpdate } from '@codemirror/view';

const SVG_NS = 'http://www.w3.org/2000/svg';

function createSvgIcon(paths: string[], size = 14): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('width', String(size));
  svg.setAttribute('height', String(size));
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '2');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  svg.setAttribute('aria-hidden', 'true');
  for (const d of paths) {
    const path = document.createElementNS(SVG_NS, 'path');
    path.setAttribute('d', d);
    svg.appendChild(path);
  }
  return svg;
}

interface TooltipController {
  attach: (el: HTMLElement, text: string) => void;
  hide: () => void;
  destroy: () => void;
}

/**
 * Lightweight portal tooltip matching shadcn's TooltipContent styling so
 * tooltips work reliably inside macOS Wails WKWebView (where native HTML
 * `title` attributes are suppressed) even inside non-React CodeMirror DOM.
 */
function createFloatingTooltipController(): TooltipController {
  let tipEl: HTMLDivElement | null = null;
  let showTimer: ReturnType<typeof setTimeout> | null = null;

  const hide = () => {
    if (showTimer) {
      clearTimeout(showTimer);
      showTimer = null;
    }
    if (tipEl) {
      tipEl.style.opacity = '0';
      tipEl.style.visibility = 'hidden';
    }
  };

  const ensureEl = () => {
    if (tipEl) return tipEl;
    const el = document.createElement('div');
    el.setAttribute('role', 'tooltip');
    el.style.position = 'fixed';
    el.style.zIndex = '9999';
    el.style.pointerEvents = 'none';
    el.style.visibility = 'hidden';
    el.style.opacity = '0';
    el.style.transition = 'opacity 100ms ease';
    el.style.backgroundColor = '#1a202c';
    el.style.color = '#eceef3';
    el.style.border = '1px solid #2a3446';
    el.style.borderRadius = '6px';
    el.style.padding = '4px 8px';
    el.style.fontSize = '11px';
    el.style.fontWeight = '500';
    el.style.fontFamily = "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Inter', system-ui, sans-serif";
    el.style.lineHeight = '1.35';
    el.style.whiteSpace = 'nowrap';
    el.style.boxShadow = '0 10px 24px rgba(0, 0, 0, 0.5)';
    document.body.appendChild(el);
    tipEl = el;
    return el;
  };

  const show = (anchor: HTMLElement, text: string) => {
    const el = ensureEl();
    el.textContent = text;
    el.style.visibility = 'visible';
    el.style.left = '0px';
    el.style.top = '0px';
    const rect = anchor.getBoundingClientRect();
    const tipRect = el.getBoundingClientRect();
    const margin = 8;
    let left = rect.left + rect.width / 2 - tipRect.width / 2;
    left = Math.max(margin, Math.min(window.innerWidth - tipRect.width - margin, left));
    let top = rect.bottom + 6;
    if (top + tipRect.height + margin > window.innerHeight) {
      top = Math.max(margin, rect.top - tipRect.height - 6);
    }
    el.style.left = `${Math.round(left)}px`;
    el.style.top = `${Math.round(top)}px`;
    el.style.opacity = '1';
  };

  const attach = (el: HTMLElement, text: string) => {
    el.addEventListener('mouseenter', () => {
      if (showTimer) clearTimeout(showTimer);
      showTimer = setTimeout(() => {
        showTimer = null;
        show(el, text);
      }, 150);
    });
    el.addEventListener('mouseleave', hide);
    el.addEventListener('mousedown', hide);
    el.addEventListener('blur', hide);
  };

  const destroy = () => {
    hide();
    if (tipEl) {
      tipEl.remove();
      tipEl = null;
    }
  };

  return { attach, hide, destroy };
}

function createIconButton(
  title: string,
  content: Node | string,
  onClick: () => void,
  tooltip: TooltipController,
  extraClass = '',
): HTMLButtonElement {
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.setAttribute('aria-label', title);
  btn.className = extraClass ? `conduit-search-icon-btn ${extraClass}` : 'conduit-search-icon-btn';
  if (typeof content === 'string') {
    btn.textContent = content;
  } else {
    btn.appendChild(content);
  }
  tooltip.attach(btn, title);
  btn.addEventListener('click', (e) => {
    e.preventDefault();
    tooltip.hide();
    onClick();
  });
  return btn;
}

function countMatches(view: EditorView, query: SearchQuery): { total: number; current: number } {
  if (!query.valid || !query.search) return { total: 0, current: 0 };
  const cursor = query.getCursor(view.state);
  const sel = view.state.selection.main;
  let total = 0;
  let current = 0;
  const maxScan = 1000;
  let next = cursor.next();
  while (!next.done && total < maxScan) {
    total++;
    if (next.value.from === sel.from && next.value.to === sel.to) {
      current = total;
    } else if (current === 0 && next.value.from >= sel.from) {
      current = total;
    }
    next = cursor.next();
  }
  return { total, current };
}

/**
 * Custom VS Code / Orca-styled icon-first Find & Replace panel for CodeMirror 6.
 */
export function createConduitSearchPanel(view: EditorView): Panel {
  let query = getSearchQuery(view.state);
  let replaceOpen = false;
  const tooltip = createFloatingTooltipController();

  const dom = document.createElement('div');
  dom.className = 'conduit-search-panel';
  dom.setAttribute('role', 'region');
  dom.setAttribute('aria-label', 'Find and replace');

  // --- Row 1: Find ---
  const findRow = document.createElement('div');
  findRow.className = 'conduit-search-row';

  const chevronSvg = createSvgIcon(['m9 18 6-6-6-6'], 13);
  const toggleReplaceBtn = createIconButton(
    'Toggle Replace',
    chevronSvg,
    () => {
      replaceOpen = !replaceOpen;
      replaceRow.style.display = replaceOpen ? 'flex' : 'none';
      toggleReplaceBtn.classList.toggle('is-expanded', replaceOpen);
      toggleReplaceBtn.setAttribute('aria-expanded', String(replaceOpen));
      if (replaceOpen) {
        replaceInput.focus();
        replaceInput.select();
      }
    },
    tooltip,
    'conduit-search-chevron',
  );
  toggleReplaceBtn.setAttribute('aria-expanded', 'false');

  // Search input + inline option toggles (Aa, ab, .*)
  const inputWrap = document.createElement('div');
  inputWrap.className = 'conduit-search-input-wrap';

  const searchInput = document.createElement('input');
  searchInput.type = 'text';
  searchInput.name = 'search';
  searchInput.placeholder = 'Find';
  searchInput.value = query.search;
  searchInput.setAttribute('main-field', 'true');
  searchInput.setAttribute('aria-label', 'Find');
  searchInput.className = 'conduit-search-input';

  const togglesWrap = document.createElement('div');
  togglesWrap.className = 'conduit-search-toggles';

  const commitQuery = (patch: Partial<{ search: string; replace: string; caseSensitive: boolean; regexp: boolean; wholeWord: boolean }>) => {
    const next = new SearchQuery({
      search: patch.search ?? searchInput.value,
      replace: patch.replace ?? replaceInput.value,
      caseSensitive: patch.caseSensitive ?? query.caseSensitive,
      regexp: patch.regexp ?? query.regexp,
      wholeWord: patch.wholeWord ?? query.wholeWord,
      literal: query.literal,
    });
    if (!next.eq(query)) {
      query = next;
      view.dispatch({ effects: setSearchQuery.of(query) });
    }
    syncUI();
  };

  const caseBtn = createIconButton(
    'Match Case',
    'Aa',
    () => commitQuery({ caseSensitive: !query.caseSensitive }),
    tooltip,
    'conduit-search-toggle-btn',
  );
  const wordBtn = createIconButton(
    'Match Whole Word',
    'ab',
    () => commitQuery({ wholeWord: !query.wholeWord }),
    tooltip,
    'conduit-search-toggle-btn conduit-search-word-btn',
  );
  const regexBtn = createIconButton(
    'Use Regular Expression',
    '.*',
    () => commitQuery({ regexp: !query.regexp }),
    tooltip,
    'conduit-search-toggle-btn',
  );

  togglesWrap.append(caseBtn, wordBtn, regexBtn);
  inputWrap.append(searchInput, togglesWrap);

  const matchCountEl = document.createElement('span');
  matchCountEl.className = 'conduit-search-count';
  matchCountEl.setAttribute('aria-live', 'polite');

  const prevBtn = createIconButton(
    'Previous Match (⇧Enter)',
    createSvgIcon(['m18 15-6-6-6 6'], 14),
    () => findPrevious(view),
    tooltip,
  );
  const nextBtn = createIconButton(
    'Next Match (Enter)',
    createSvgIcon(['m6 9 6 6 6-6'], 14),
    () => findNext(view),
    tooltip,
  );
  const allBtn = createIconButton(
    'Select All Matches',
    createSvgIcon(['M3 6h18', 'M3 12h18', 'M3 18h12'], 13),
    () => selectMatches(view),
    tooltip,
  );
  const closeBtn = createIconButton(
    'Close (Esc)',
    createSvgIcon(['M18 6 6 18', 'm6 6 12 12'], 14),
    () => {
      closeSearchPanel(view);
      view.focus();
    },
    tooltip,
    'conduit-search-close',
  );

  findRow.append(toggleReplaceBtn, inputWrap, matchCountEl, prevBtn, nextBtn, allBtn, closeBtn);

  // --- Row 2: Replace (collapsed by default) ---
  const replaceRow = document.createElement('div');
  replaceRow.className = 'conduit-search-row conduit-search-replace-row';
  replaceRow.style.display = 'none';

  const spacer = document.createElement('span');
  spacer.className = 'conduit-search-spacer';

  const replaceWrap = document.createElement('div');
  replaceWrap.className = 'conduit-search-input-wrap';

  const replaceInput = document.createElement('input');
  replaceInput.type = 'text';
  replaceInput.name = 'replace';
  replaceInput.placeholder = 'Replace';
  replaceInput.value = query.replace;
  replaceInput.setAttribute('aria-label', 'Replace');
  replaceInput.className = 'conduit-search-input';
  replaceWrap.appendChild(replaceInput);

  // Replace single icon (arrow-right-left / replace)
  const replaceOneBtn = createIconButton(
    'Replace (Enter)',
    createSvgIcon(['M14 4h6v6', 'M20 4 9 15', 'M4 20h10'], 13),
    () => replaceNext(view),
    tooltip,
  );
  // Replace all icon (double arrows / refresh)
  const replaceAllBtn = createIconButton(
    'Replace All (⌘⌥Enter)',
    createSvgIcon(['M3 12a9 9 0 0 1 15-6.7L21 8', 'M21 3v5h-5', 'M21 12a9 9 0 0 1-15 6.7L3 16', 'M8 16H3v5'], 13),
    () => replaceAll(view),
    tooltip,
  );

  replaceRow.append(spacer, replaceWrap, replaceOneBtn, replaceAllBtn);
  dom.append(findRow, replaceRow);

  // Event wiring
  searchInput.addEventListener('input', () => commitQuery({ search: searchInput.value }));
  replaceInput.addEventListener('input', () => commitQuery({ replace: replaceInput.value }));

  searchInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      if (e.shiftKey) {
        findPrevious(view);
      } else {
        findNext(view);
      }
      syncUI();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      closeSearchPanel(view);
      view.focus();
    }
  });

  replaceInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      if (e.metaKey || e.ctrlKey || e.altKey) {
        replaceAll(view);
      } else {
        replaceNext(view);
      }
      syncUI();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      closeSearchPanel(view);
      view.focus();
    }
  });

  const syncUI = () => {
    caseBtn.classList.toggle('is-active', query.caseSensitive);
    caseBtn.setAttribute('aria-pressed', String(query.caseSensitive));
    wordBtn.classList.toggle('is-active', query.wholeWord);
    wordBtn.setAttribute('aria-pressed', String(query.wholeWord));
    regexBtn.classList.toggle('is-active', query.regexp);
    regexBtn.setAttribute('aria-pressed', String(query.regexp));

    if (!query.search) {
      matchCountEl.textContent = '';
      matchCountEl.classList.remove('is-empty');
      return;
    }
    if (!query.valid) {
      matchCountEl.textContent = 'Invalid';
      matchCountEl.classList.add('is-empty');
      return;
    }
    const { total, current } = countMatches(view, query);
    if (total === 0) {
      matchCountEl.textContent = 'No results';
      matchCountEl.classList.add('is-empty');
    } else {
      const cap = total >= 1000 ? '999+' : String(total);
      matchCountEl.textContent = current > 0 ? `${current}/${cap}` : cap;
      matchCountEl.classList.remove('is-empty');
    }
  };

  syncUI();

  return {
    dom,
    top: true,
    mount() {
      searchInput.focus();
      searchInput.select();
    },
    destroy() {
      tooltip.destroy();
    },
    update(update: ViewUpdate) {
      let queryChanged = false;
      for (const tr of update.transactions) {
        for (const effect of tr.effects) {
          if (effect.is(setSearchQuery)) {
            query = effect.value;
            queryChanged = true;
            if (searchInput.value !== query.search) searchInput.value = query.search;
            if (replaceInput.value !== query.replace) replaceInput.value = query.replace;
          }
        }
      }
      if (queryChanged || update.docChanged || update.selectionSet) {
        syncUI();
      }
    },
  };
}
