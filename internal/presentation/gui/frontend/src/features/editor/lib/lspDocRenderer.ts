import { highlightFileLines } from '@/shared/lib/highlight';
import { openExternalURL } from '@/shared/lib/openExternal';
import type { LSPLocationDTO, LSPSignatureHelpDTO } from '@/shared/api/types';

type DocBlock =
  | { kind: 'code'; lang: string; code: string }
  | { kind: 'hr' }
  | { kind: 'heading'; text: string }
  | { kind: 'list'; items: string[] }
  | { kind: 'paragraph'; text: string };

/**
 * Parses LSP Markdown (gopls, tsserver, pyright, rust-analyzer) into clean
 * structural blocks: fenced code blocks, horizontal rules (---), headings,
 * bullet lists, and paragraphs.
 */
function parseLspMarkdown(raw: string): DocBlock[] {
  const blocks: DocBlock[] = [];
  const normalized = raw.replace(/\r\n/g, '\n').trim();
  if (!normalized) return blocks;

  const fenceRe = /```([\w+-]*)\n([\s\S]*?)```/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  const pushProse = (segment: string) => {
    const lines = segment.split('\n');
    let paraBuf: string[] = [];
    let listBuf: string[] = [];

    const flushPara = () => {
      if (!paraBuf.length) return;
      const text = paraBuf.join(' ').replace(/\s+/g, ' ').trim();
      if (text) blocks.push({ kind: 'paragraph', text });
      paraBuf = [];
    };

    const flushList = () => {
      if (!listBuf.length) return;
      blocks.push({ kind: 'list', items: [...listBuf] });
      listBuf = [];
    };

    for (const rawLine of lines) {
      const line = rawLine.trim();
      if (!line) {
        flushPara();
        flushList();
        continue;
      }
      if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(line)) {
        flushPara();
        flushList();
        blocks.push({ kind: 'hr' });
        continue;
      }
      const headingMatch = /^#{1,4}\s+(.+)$/.exec(line);
      if (headingMatch) {
        flushPara();
        flushList();
        blocks.push({ kind: 'heading', text: headingMatch[1].trim() });
        continue;
      }
      const listMatch = /^[-*•]\s+(.+)$/.exec(line);
      if (listMatch) {
        flushPara();
        listBuf.push(listMatch[1].trim());
        continue;
      }
      flushList();
      paraBuf.push(line);
    }

    flushPara();
    flushList();
  };

  while ((match = fenceRe.exec(normalized)) !== null) {
    if (match.index > lastIndex) {
      pushProse(normalized.slice(lastIndex, match.index));
    }
    const lang = match[1].trim();
    const code = match[2].replace(/\n$/, '');
    if (code.trim()) {
      blocks.push({ kind: 'code', lang, code });
    }
    lastIndex = fenceRe.lastIndex;
  }

  if (lastIndex < normalized.length) {
    pushProse(normalized.slice(lastIndex));
  }

  // Collapse leading, trailing, or consecutive HRs so cards never show empty dividers.
  const cleaned: DocBlock[] = [];
  for (const b of blocks) {
    if (b.kind === 'hr') {
      if (cleaned.length === 0 || cleaned[cleaned.length - 1].kind === 'hr') continue;
    }
    cleaned.push(b);
  }
  if (cleaned.length > 0 && cleaned[cleaned.length - 1].kind === 'hr') {
    cleaned.pop();
  }
  return cleaned;
}

/**
 * Safely appends inline Markdown tokens (`code`, **bold**, [label](https://...))
 * using pure DOM nodes (no unsafe innerHTML on user/doc prose).
 */
function appendInlineMarkdown(parent: HTMLElement, text: string) {
  const tokenRe = /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|`([^`]+)`|\*\*([^*]+)\*\*/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = tokenRe.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parent.appendChild(document.createTextNode(text.slice(lastIndex, match.index)));
    }

    if (match[1] !== undefined && match[2] !== undefined) {
      const href = match[2];
      const a = document.createElement('a');
      a.href = href;
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
      a.className = 'conduit-lsp-link';
      // Strip backticks inside link labels like [`fmt.Println` on pkg.go.dev]
      const cleanLabel = match[1].replace(/`([^`]+)`/g, '$1');
      a.textContent = `${cleanLabel} ↗`;
      a.addEventListener('mousedown', (e) => {
        e.stopPropagation();
      });
      a.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        openExternalURL(href);
      });
      parent.appendChild(a);
    } else if (match[3] !== undefined) {
      const code = document.createElement('code');
      code.className = 'conduit-lsp-inline-code';
      code.textContent = match[3];
      parent.appendChild(code);
    } else if (match[4] !== undefined) {
      const strong = document.createElement('strong');
      strong.className = 'conduit-lsp-strong';
      strong.textContent = match[4];
      parent.appendChild(strong);
    }

    lastIndex = tokenRe.lastIndex;
  }

  if (lastIndex < text.length) {
    parent.appendChild(document.createTextNode(text.slice(lastIndex)));
  }
}

/**
 * Renders a syntax-highlighted code block using Conduit's highlight.js palette.
 * `highlightFileLines` HTML-escapes all source tokens before wrapping in spans.
 */
function buildCodeBlockDOM(code: string, lang: string, isTopHeader: boolean): HTMLElement {
  const wrap = document.createElement('div');
  wrap.className = isTopHeader ? 'conduit-lsp-code-header' : 'conduit-lsp-code-block';

  const pre = document.createElement('pre');
  pre.className = 'conduit-lsp-pre';

  const highlightedLines = highlightFileLines(code, lang || undefined);
  highlightedLines.forEach((lineHtml, idx) => {
    const row = document.createElement('div');
    row.className = 'conduit-lsp-code-line';
    // highlightFileLines escapes raw text and emits only hljs <span class="..."> tags.
    row.innerHTML = lineHtml || ' ';
    if (idx === highlightedLines.length - 1 && !code.endsWith('\n') && !lineHtml) return;
    pre.appendChild(row);
  });

  wrap.appendChild(pre);
  return wrap;
}

function appendParsedBlocks(container: HTMLElement, blocks: DocBlock[], proseClass?: string) {
  let proseSection: HTMLElement | null = null;

  const ensureSection = () => {
    if (!proseSection) {
      proseSection = document.createElement('div');
      proseSection.className = proseClass ? `conduit-lsp-section ${proseClass}` : 'conduit-lsp-section';
      container.appendChild(proseSection);
    }
    return proseSection;
  };

  blocks.forEach((block, idx) => {
    if (block.kind === 'hr') {
      proseSection = null;
      // Avoid double border if immediately preceded by top code header
      const prev = blocks[idx - 1];
      if (prev && prev.kind === 'code' && idx === 1) {
        return;
      }
      const hr = document.createElement('div');
      hr.className = 'conduit-lsp-divider';
      container.appendChild(hr);
      return;
    }

    if (block.kind === 'code') {
      const isTopHeader = idx === 0 && container.childElementCount === 0;
      if (isTopHeader) {
        proseSection = null;
        container.appendChild(buildCodeBlockDOM(block.code, block.lang, true));
      } else {
        const sec = ensureSection();
        sec.appendChild(buildCodeBlockDOM(block.code, block.lang, false));
      }
      return;
    }

    const sec = ensureSection();

    if (block.kind === 'heading') {
      const h = document.createElement('div');
      h.className = 'conduit-lsp-heading';
      appendInlineMarkdown(h, block.text);
      sec.appendChild(h);
      return;
    }

    if (block.kind === 'list') {
      const ul = document.createElement('ul');
      ul.className = 'conduit-lsp-list';
      for (const item of block.items) {
        const li = document.createElement('li');
        appendInlineMarkdown(li, item);
        ul.appendChild(li);
      }
      sec.appendChild(ul);
      return;
    }

    const p = document.createElement('p');
    p.className = 'conduit-lsp-paragraph';
    appendInlineMarkdown(p, block.text);
    sec.appendChild(p);
  });
}

export interface DocCardOptions {
  definition?: LSPLocationDTO | null;
  onOpenDefinition?: (loc: LSPLocationDTO) => void;
}

/**
 * Renders LSP hover or autocomplete side documentation cards.
 */
export function buildDocCardDOM(
  signature: string,
  docText: string,
  defaultLang = '',
  options?: DocCardOptions,
): HTMLElement {
  const root = document.createElement('div');
  root.className = 'conduit-lsp-card';

  const trimmedSig = signature.trim();
  if (trimmedSig) {
    root.appendChild(buildCodeBlockDOM(trimmedSig, defaultLang, true));
  }

  const blocks = parseLspMarkdown(docText);
  if (blocks.length > 0) {
    appendParsedBlocks(root, blocks);
  }

  const def = options?.definition;
  if (def && !def.external && def.path && options?.onOpenDefinition) {
    const lineNo = (def.range?.start?.line ?? 0) + 1;
    const footer = document.createElement('div');
    footer.className = 'conduit-lsp-def-footer';

    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'conduit-lsp-def-btn';
    btn.title = `Open ${def.path} at line ${lineNo}`;

    const label = document.createElement('span');
    label.textContent = `${def.path}:${lineNo}`;
    const arrow = document.createElement('span');
    arrow.className = 'conduit-lsp-def-arrow';
    arrow.textContent = 'Go to definition →';

    btn.append(label, arrow);
    btn.addEventListener('mousedown', (e) => {
      e.stopPropagation();
    });
    btn.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      options.onOpenDefinition?.(def);
    });

    footer.appendChild(btn);
    root.appendChild(footer);
  }

  return root;
}

/**
 * Renders a VS Code-style cursor-anchored signature help card:
 * - Monospace signature header with the active parameter highlighted in bright blue
 * - Formatted active parameter docs + function documentation underneath
 */
export function buildSignatureHelpDOM(sig: LSPSignatureHelpDTO): HTMLElement {
  const root = document.createElement('div');
  root.className = 'conduit-lsp-card conduit-lsp-sig-card';
  root.setAttribute('role', 'status');
  root.setAttribute('aria-label', 'Function signature help');

  const activeParam = sig.parameters?.[sig.active_parameter];
  const paramDoc = activeParam?.documentation?.trim() ?? '';
  const fnDoc = sig.documentation?.trim() ?? '';

  const header = document.createElement('div');
  header.className = 'conduit-lsp-sig-header';

  const sigLine = document.createElement('div');
  sigLine.className = 'conduit-lsp-sig-label';

  const label = sig.label || '';
  const activeLabel = activeParam?.label?.trim() ?? '';
  const parenStart = label.indexOf('(');
  const searchFrom = parenStart >= 0 ? parenStart + 1 : 0;
  const matchIdx = activeLabel ? label.indexOf(activeLabel, searchFrom) : -1;

  if (matchIdx >= 0) {
    const before = document.createElement('span');
    before.textContent = label.slice(0, matchIdx);
    const activeSpan = document.createElement('span');
    activeSpan.className = 'conduit-lsp-sig-active-param';
    activeSpan.textContent = label.slice(matchIdx, matchIdx + activeLabel.length);
    const after = document.createElement('span');
    after.textContent = label.slice(matchIdx + activeLabel.length);
    sigLine.append(before, activeSpan, after);
  } else {
    sigLine.textContent = label;
  }
  header.appendChild(sigLine);

  const params = sig.parameters ?? [];
  if (params.length > 1) {
    const badge = document.createElement('span');
    badge.className = 'conduit-lsp-sig-counter';
    const clampedIdx = Math.min(params.length, Math.max(1, (sig.active_parameter ?? 0) + 1));
    badge.textContent = `${clampedIdx}/${params.length}`;
    header.appendChild(badge);
  }

  root.appendChild(header);

  if (paramDoc || fnDoc) {
    const body = document.createElement('div');
    body.className = 'conduit-lsp-sig-body';

    if (paramDoc) {
      appendParsedBlocks(body, parseLspMarkdown(paramDoc), 'conduit-lsp-param-doc');
    }
    if (fnDoc) {
      if (paramDoc) {
        const div = document.createElement('div');
        div.className = 'conduit-lsp-divider';
        body.appendChild(div);
      }
      appendParsedBlocks(body, parseLspMarkdown(fnDoc));
    }
    root.appendChild(body);
  }

  return root;
}
