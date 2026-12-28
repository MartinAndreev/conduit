export const MAX_VISUALS_PER_MESSAGE = 8;
export const VISUAL_MIN_HEIGHT = 80;
export const VISUAL_MAX_HEIGHT = 4000;
export const VISUAL_DEFAULT_HEIGHT = 260;

const MAX_DIRECTIVE_LINE_LENGTH = 512;
const VISUAL_ID_RE = /^vis_[a-f0-9]{16,32}$/;
const DIRECTIVE_OUTER_RE = /^::conduit-visual\{([^}]{1,480})\}$/;
const ATTR_PAIR_RE = /([a-zA-Z_][a-zA-Z0-9_-]*)="((?:\\.|[^"\\])*)"/g;

export interface VisualDirective {
  id: string;
  title: string;
}

const ALLOWED_EXTERNAL_ORIGINS = [
  'https://cdn.jsdelivr.net',
  'https://unpkg.com',
  'https://cdnjs.cloudflare.com',
  'https://esm.sh',
  'https://fonts.googleapis.com',
  'https://fonts.gstatic.com',
].join(' ');

export function parseVisualDirectiveLine(rawLine: string): VisualDirective | null {
  const trimmed = rawLine.trim();
  if (!trimmed.startsWith('::conduit-visual{') || trimmed.length > MAX_DIRECTIVE_LINE_LENGTH) {
    return null;
  }
  const outer = DIRECTIVE_OUTER_RE.exec(trimmed);
  if (!outer) return null;

  const attrs: Record<string, string> = {};
  const body = outer[1];
  let matchedLen = 0;
  for (const m of body.matchAll(ATTR_PAIR_RE)) {
    const key = m[1];
    const unescaped = m[2].replace(/\\(["\\])/g, '$1');
    attrs[key] = unescaped;
    matchedLen += m[0].length;
  }
  // Ensure there wasn't stray unparsed junk outside whitespace between attributes.
  if (matchedLen === 0 || body.replace(ATTR_PAIR_RE, '').trim() !== '') {
    return null;
  }

  const id = (attrs.id ?? '').trim();
  if (!VISUAL_ID_RE.test(id)) return null;

  const title = (attrs.title ?? '').trim() || 'Interactive Visual';
  return { id, title };
}

export function hasVisualDirective(markdown: string): boolean {
  if (!markdown || !markdown.includes('::conduit-visual{')) return false;
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  let inFence = false;
  for (const line of lines) {
    if (/^```/.test(line.trim())) {
      inFence = !inFence;
      continue;
    }
    if (!inFence && parseVisualDirectiveLine(line)) {
      return true;
    }
  }
  return false;
}

export function generateRandomHex(byteLength = 16): string {
  const bytes = new Uint8Array(byteLength);
  if (typeof globalThis.crypto?.getRandomValues === 'function') {
    globalThis.crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < byteLength; i++) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

const HOST_THEME_VARS = [
  '--background',
  '--foreground',
  '--card',
  '--card-foreground',
  '--panel',
  '--popover',
  '--popover-foreground',
  '--primary',
  '--primary-foreground',
  '--secondary',
  '--secondary-foreground',
  '--muted',
  '--muted-foreground',
  '--accent',
  '--accent-foreground',
  '--destructive',
  '--border',
  '--input',
  '--ring',
  '--radius',
  '--font-sans',
  '--font-mono',
  '--conduit-chat-font-size',
  '--conduit-code-font-size',
] as const;

function sanitizeCssValue(value: string): string {
  return value.replace(/[;{}<>\\]/g, '').trim();
}

export interface HostVisualTheme {
  css: string;
  colorScheme: 'dark' | 'light';
}

export function readHostVisualTheme(): HostVisualTheme {
  if (typeof document === 'undefined' || typeof window === 'undefined') {
    return {
      colorScheme: 'dark',
      css: ':root { color-scheme: dark; --background: #13151d; --foreground: #e6e9f2; --card: #1a1d28; --panel: #161923; --border: #2a2f42; --primary: #8b5cf6; --muted-foreground: #94a3b8; --chart-1: #8b5cf6; --chart-2: #38bdf8; --chart-3: #34d399; --chart-4: #fbbf24; --chart-5: #f472b6; --diagram-line: #64748b; }',
    };
  }

  const root = document.documentElement;
  const computed = window.getComputedStyle(root);
  const isLight = root.classList.contains('light') || root.dataset.theme === 'light';
  const colorScheme: 'dark' | 'light' = isLight ? 'light' : 'dark';

  const decls: string[] = [`color-scheme: ${colorScheme}`];
  for (const name of HOST_THEME_VARS) {
    const raw = computed.getPropertyValue(name);
    const clean = sanitizeCssValue(raw);
    if (clean) {
      decls.push(`${name}: ${clean}`);
    }
  }

  // Cohesive Conduit palette tokens for charts and diagrams.
  if (colorScheme === 'dark') {
    decls.push(
      '--chart-1: #8b5cf6',
      '--chart-2: #38bdf8',
      '--chart-3: #34d399',
      '--chart-4: #fbbf24',
      '--chart-5: #f472b6',
      '--diagram-line: rgba(148, 163, 184, 0.55)',
    );
  } else {
    decls.push(
      '--chart-1: #7c3aed',
      '--chart-2: #0284c7',
      '--chart-3: #059669',
      '--chart-4: #d97706',
      '--chart-5: #db2777',
      '--diagram-line: rgba(71, 85, 105, 0.5)',
    );
  }

  return {
    colorScheme,
    css: `:root { ${decls.join('; ')}; }`,
  };
}

export function buildVisualCSP(opts: { allowExternalOrigins: boolean; nonce: string }): string {
  if (!opts.allowExternalOrigins) {
    return [
      "default-src 'none'",
      `script-src 'nonce-${opts.nonce}'`,
      "style-src 'unsafe-inline' data: blob:",
      "font-src data: blob:",
      "img-src data: blob:",
      "connect-src 'none'",
      "frame-src 'none'",
      "child-src 'none'",
      "worker-src 'none'",
      "object-src 'none'",
      "media-src 'none'",
      "manifest-src 'none'",
      "form-action 'none'",
      "base-uri 'none'",
    ].join('; ');
  }

  return [
    "default-src 'none'",
    `script-src 'unsafe-inline' data: blob: ${ALLOWED_EXTERNAL_ORIGINS}`,
    `style-src 'unsafe-inline' data: blob: ${ALLOWED_EXTERNAL_ORIGINS}`,
    `font-src data: blob: ${ALLOWED_EXTERNAL_ORIGINS}`,
    `img-src data: blob: ${ALLOWED_EXTERNAL_ORIGINS}`,
    "connect-src 'none'",
    "frame-src 'none'",
    "child-src 'none'",
    "worker-src 'none'",
    "object-src 'none'",
    "media-src 'none'",
    "manifest-src 'none'",
    "form-action 'none'",
    "base-uri 'none'",
  ].join('; ');
}

function escapeAttr(value: string): string {
  return value.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

function buildShellScript(channel: string, nonce: string): string {
  const safeChannel = JSON.stringify(channel);
  return `<script nonce="${escapeAttr(nonce)}">
(function() {
  var CHANNEL = ${safeChannel};
  try {
    var current = document.currentScript;
    if (current) {
      current.removeAttribute('nonce');
    }
    var cspMeta = document.querySelector('meta[http-equiv="Content-Security-Policy"]');
    if (cspMeta && cspMeta.parentNode) {
      cspMeta.parentNode.removeChild(cspMeta);
    }
  } catch (_) {}

  try {
    Object.defineProperty(window, 'open', {
      value: function() { return null; },
      configurable: false,
      writable: false
    });
  } catch (_) {}
  try {
    if ('RTCPeerConnection' in window) window.RTCPeerConnection = undefined;
    if ('webkitRTCPeerConnection' in window) window.webkitRTCPeerConnection = undefined;
  } catch (_) {}

  document.addEventListener('submit', function(e) {
    e.preventDefault();
    e.stopImmediatePropagation();
  }, true);

  try {
    if (window.navigation && typeof window.navigation.addEventListener === 'function') {
      window.navigation.addEventListener('navigate', function(e) {
        if (e.hashChange) return;
        if (e.cancelable) e.preventDefault();
      });
    }
  } catch (_) {}

  document.addEventListener('click', function(e) {
    var target = e.target;
    while (target && target !== document && target.tagName !== 'A') {
      target = target.parentElement;
    }
    if (!target || target.tagName !== 'A') return;
    var rawHref = target.getAttribute('href');
    if (!rawHref || rawHref.charAt(0) === '#') return;
    e.preventDefault();
    e.stopPropagation();
    if (!e.isTrusted) return;
    try {
      var parsed = new URL(rawHref, 'https://invalid.local');
      if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
        window.parent.postMessage({
          type: 'conduit-visual-open-link',
          channel: CHANNEL,
          href: parsed.href
        }, '*');
      }
    } catch (_) {}
  }, true);

  window.addEventListener('message', function(e) {
    var data = e.data;
    if (!data || data.channel !== CHANNEL) return;
    if (data.type === 'conduit-visual-theme' && typeof data.css === 'string') {
      var styleEl = document.getElementById('conduit-visual-theme');
      if (styleEl) styleEl.textContent = data.css;
      if (data.colorScheme === 'dark' || data.colorScheme === 'light') {
        document.documentElement.style.colorScheme = data.colorScheme;
      }
    }
  });

  var rafPending = false;
  var lastHeight = 0;
  function measureHeight() {
    rafPending = false;
    var body = document.body;
    if (!body) return;
    var rect = body.getBoundingClientRect();
    var h = Math.ceil(Math.max(rect ? rect.height : 0, body.offsetHeight || 0));
    if (h > 0 && h !== lastHeight) {
      lastHeight = h;
      window.parent.postMessage({
        type: 'conduit-visual-height',
        channel: CHANNEL,
        height: h
      }, '*');
    }
  }
  function scheduleMeasure() {
    if (rafPending) return;
    rafPending = true;
    window.requestAnimationFrame(measureHeight);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', function() {
      scheduleMeasure();
      if (typeof ResizeObserver === 'function' && document.body) {
        new ResizeObserver(scheduleMeasure).observe(document.body);
      }
      if (typeof MutationObserver === 'function' && document.body) {
        new MutationObserver(scheduleMeasure).observe(document.body, {
          childList: true, subtree: true, attributes: true, characterData: true
        });
      }
    });
  } else {
    scheduleMeasure();
    if (typeof ResizeObserver === 'function' && document.body) {
      new ResizeObserver(scheduleMeasure).observe(document.body);
    }
    if (typeof MutationObserver === 'function' && document.body) {
      new MutationObserver(scheduleMeasure).observe(document.body, {
        childList: true, subtree: true, attributes: true, characterData: true
      });
    }
  }
  window.addEventListener('load', scheduleMeasure);
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(scheduleMeasure);
  }
})();
</script>`;
}

export interface BuildSrcDocOptions {
  html: string;
  channel: string;
  nonce: string;
  theme: HostVisualTheme;
  allowExternalOrigins: boolean;
}

export function buildVisualSrcDoc(opts: BuildSrcDocOptions): string {
  const csp = buildVisualCSP({
    allowExternalOrigins: opts.allowExternalOrigins,
    nonce: opts.nonce,
  });

  const headInject = [
    '<meta charset="utf-8">',
    '<meta name="viewport" content="width=device-width, initial-scale=1">',
    '<base href="about:srcdoc">',
    `<meta http-equiv="Content-Security-Policy" content="${escapeAttr(csp)}">`,
    `<style id="conduit-visual-theme">${opts.theme.css}</style>`,
    `<style id="conduit-visual-base">
      *, *::before, *::after { box-sizing: border-box; }
      html {
        height: auto !important;
        min-height: 0 !important;
        margin: 0;
        padding: 0;
        background: transparent;
      }
      body {
        height: auto !important;
        min-height: 0 !important;
        display: flow-root;
        margin: 0;
        padding: 14px 16px;
        background: transparent;
        color: var(--foreground, #e6e9f2);
        font-family: var(--font-sans, ui-sans-serif, system-ui, -apple-system, sans-serif);
        font-size: var(--conduit-chat-font-size, 14px);
        line-height: 1.5;
        overflow-x: auto;
        overflow-y: hidden;
        -webkit-font-smoothing: antialiased;
      }
      img, svg, canvas, video { max-width: 100%; height: auto; }
      code, pre { font-family: var(--font-mono, ui-monospace, SFMono-Regular, monospace); }
      a { color: var(--primary, #8b5cf6); }
    </style>`,
    buildShellScript(opts.channel, opts.nonce),
  ].join('\n');

  const raw = opts.html.trim();
  const hasHeadTag = /<head\b[^>]*>/i.test(raw);
  const hasHtmlTag = /<html\b[^>]*>/i.test(raw);

  if (hasHeadTag) {
    return raw.replace(/<head\b[^>]*>/i, (match) => `${match}\n${headInject}`);
  }
  if (hasHtmlTag) {
    return raw.replace(/<html\b[^>]*>/i, (match) => `${match}\n<head>\n${headInject}\n</head>`);
  }

  return `<!doctype html>
<html lang="en" style="color-scheme:${opts.theme.colorScheme}">
<head>
${headInject}
</head>
<body>
${raw}
</body>
</html>`;
}

export interface HeightGovernor {
  accept: (rawHeight: number, nowMs?: number) => number | null;
}

/**
 * Prevents runaway iframe height feedback loops (e.g., 100vh + margin oscillating
 * forever) by capping updates/sec and latching monotonic growth loops.
 */
export function createHeightGovernor(): HeightGovernor {
  let windowStart = 0;
  let updatesInWindow = 0;
  let consecutiveGrows = 0;
  let lastAccepted = VISUAL_DEFAULT_HEIGHT;
  let lastAcceptedAt = 0;
  let latched = false;

  return {
    accept(rawHeight: number, nowMs = Date.now()): number | null {
      if (latched || !Number.isFinite(rawHeight)) return null;
      const clamped = Math.max(VISUAL_MIN_HEIGHT, Math.min(VISUAL_MAX_HEIGHT, Math.ceil(rawHeight)));
      if (clamped === lastAccepted) return null;

      if (nowMs - windowStart > 1000) {
        windowStart = nowMs;
        updatesInWindow = 0;
      }
      updatesInWindow++;
      if (updatesInWindow > 20) {
        latched = true;
        return null;
      }

      if (nowMs - lastAcceptedAt > 400) {
        consecutiveGrows = 0;
      }
      if (clamped > lastAccepted && clamped - lastAccepted <= 120) {
        consecutiveGrows++;
        if (consecutiveGrows >= 12) {
          latched = true;
          return null;
        }
      } else {
        consecutiveGrows = 0;
      }

      lastAccepted = clamped;
      lastAcceptedAt = nowMs;
      return clamped;
    },
  };
}
