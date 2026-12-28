import type {
  BrowserConsoleEntryDTO,
  BrowserElementInspectionDTO,
  BrowserNetworkEntryDTO,
} from '@/shared/api/types';

export interface NormalizedCropRect {
  x: number; // 0..1
  y: number; // 0..1
  width: number; // 0..1
  height: number; // 0..1
}

export interface FormatAnnotationPacketInput {
  note: string;
  url: string;
  viewportWidth: number;
  viewportHeight: number;
  inspection?: BrowserElementInspectionDTO | null;
  consoleEntries?: BrowserConsoleEntryDTO[];
  networkEntries?: BrowserNetworkEntryDTO[];
  includeLogs?: boolean;
}

const SENSITIVE_QUERY_KEYS = new Set([
  'token',
  'access_token',
  'id_token',
  'refresh_token',
  'auth',
  'auth_token',
  'api_key',
  'apikey',
  'key',
  'secret',
  'password',
  'passwd',
  'pwd',
  'session',
  'session_id',
  'sid',
  'code',
  'sig',
  'signature',
  'jwt',
  'bearer',
  'credential',
]);

/**
 * Redacts sensitive query parameters and URL userinfo before browser context is
 * sent to Thread Chat (matching backend internal/browser/rules.RedactURL).
 */
export function redactSensitiveURL(rawUrl: string): string {
  const trimmed = (rawUrl || '').trim();
  if (!trimmed) return 'about:blank';
  try {
    const parsed = new URL(trimmed);
    if (parsed.username || parsed.password) {
      parsed.username = parsed.username ? 'REDACTED' : '';
      parsed.password = parsed.password ? 'REDACTED' : '';
    }
    const keys = Array.from(new Set(parsed.searchParams.keys()));
    for (const k of keys) {
      const lower = k.toLowerCase();
      if (
        SENSITIVE_QUERY_KEYS.has(lower) ||
        lower.includes('token') ||
        lower.includes('secret') ||
        lower.includes('password') ||
        lower.includes('session') ||
        lower.includes('api_key')
      ) {
        parsed.searchParams.set(k, '[REDACTED]');
      }
    }
    return parsed.toString();
  } catch {
    return trimmed;
  }
}

/**
 * Neutralizes `@handle` tokens and embedded triple backticks in untrusted page
 * diagnostics (console/network/HTML/URL) so a website cannot inject bot routing
 * instructions into Conduit's chat orchestrator.
 */
function sanitizeUntrustedDiagnostic(text: string): string {
  return String(text || '')
    .replace(/```/g, '`\u200b`\u200b`')
    .replace(/@([a-zA-Z0-9_-]+)/g, '@\u200b$1');
}

/**
 * Formats a browser visual annotation or screenshot into a structured Markdown
 * packet for the active thread group chat while keeping inline `@bot` / `@group`
 * mentions verbatim at the top so Conduit's chat orchestrator triggers them.
 */
export function formatAnnotationChatMessage(input: FormatAnnotationPacketInput): string {
  const lines: string[] = [];
  const trimmedNote = input.note.trim();
  if (trimmedNote) {
    lines.push(trimmedNote, '');
  }

  const safeUrl = sanitizeUntrustedDiagnostic(redactSensitiveURL(input.url || 'about:blank'));
  const label = input.inspection ? 'Browser Element Annotation' : 'Browser Screenshot';
  lines.push(
    `> **${label}** · \`${safeUrl}\` · Viewport \`${input.viewportWidth}×${input.viewportHeight}\``,
  );

  if (input.inspection) {
    const ins = input.inspection;
    lines.push('');
    lines.push(`- **Selector:** \`${sanitizeUntrustedDiagnostic(ins.selector)}\``);
    if (ins.dom_path && ins.dom_path !== ins.selector) {
      lines.push(`- **DOM Path:** \`${sanitizeUntrustedDiagnostic(ins.dom_path)}\``);
    }
    lines.push(
      `- **Bounds:** \`${Math.round(ins.rect.width)}×${Math.round(ins.rect.height)}\` at \`(${Math.round(ins.rect.x)}, ${Math.round(ins.rect.y)})\` · Pin \`(${Math.round(ins.pin_x)}, ${Math.round(ins.pin_y)})\``,
    );
    if (ins.computed_styles && Object.keys(ins.computed_styles).length > 0) {
      const stylePairs = Object.entries(ins.computed_styles)
        .filter(([, v]) => Boolean(v))
        .slice(0, 10)
        .map(([k, v]) => `${k}: ${sanitizeUntrustedDiagnostic(v)}`)
        .join('; ');
      if (stylePairs) {
        lines.push(`- **Computed Styles:** \`${stylePairs}\``);
      }
    }
    if (ins.html_snippet) {
      lines.push('', '```html', sanitizeUntrustedDiagnostic(ins.html_snippet), '```');
    }
  }

  if (input.includeLogs !== false) {
    const consoleErrors = (input.consoleEntries ?? [])
      .filter((c) => c.level === 'error' || c.level === 'warning')
      .slice(-5);
    const networkErrors = (input.networkEntries ?? [])
      .filter((n) => n.failed || (n.status !== undefined && n.status >= 400))
      .slice(-5);

    if (consoleErrors.length > 0) {
      lines.push('', '**Recent Console Errors / Warnings:**', '```text');
      for (const c of consoleErrors) {
        lines.push(`[${c.level.toUpperCase()}] ${sanitizeUntrustedDiagnostic(c.text)}`);
      }
      lines.push('```');
    }
    if (networkErrors.length > 0) {
      lines.push('', '**Recent Network Errors:**', '```text');
      for (const n of networkErrors) {
        const status = n.failed
          ? `FAILED (${sanitizeUntrustedDiagnostic(n.error_text || 'network error')})`
          : `HTTP ${n.status}`;
        lines.push(`${n.method} ${status} ${sanitizeUntrustedDiagnostic(redactSensitiveURL(n.url))}`);
      }
      lines.push('```');
    }
  }

  return lines.join('\n').trim();
}

/** Computes a padded normalized crop rect around an inspected element. */
export function computeElementCropRect(
  ins: BrowserElementInspectionDTO,
  padPx = 28,
): NormalizedCropRect | null {
  if (ins.viewport_width <= 0 || ins.viewport_height <= 0) return null;
  const x0 = Math.max(0, ins.rect.x - padPx);
  const y0 = Math.max(0, ins.rect.y - padPx);
  const x1 = Math.min(ins.viewport_width, ins.rect.x + ins.rect.width + padPx);
  const y1 = Math.min(ins.viewport_height, ins.rect.y + ins.rect.height + padPx);
  const w = x1 - x0;
  const h = y1 - y0;
  if (w <= 8 || h <= 8) return null;
  return {
    x: x0 / ins.viewport_width,
    y: y0 / ins.viewport_height,
    width: w / ins.viewport_width,
    height: h / ins.viewport_height,
  };
}

/**
 * Renders the captured screenshot onto an offscreen canvas with either:
 * - full viewport (+ violet bounding box + numbered Pin #1 marker when inspected),
 * - element-focused crop (+ relative bounding box & Pin #1), or
 * - a user-dragged region crop.
 * Returns raw base64 PNG (without data URL prefix).
 */
export async function renderAnnotatedScreenshotPNG(opts: {
  base64PNG: string;
  inspection?: BrowserElementInspectionDTO | null;
  cropRect?: NormalizedCropRect | null;
}): Promise<string> {
  if (!opts.base64PNG) return '';
  if (typeof document === 'undefined' || typeof Image === 'undefined') {
    return opts.base64PNG;
  }

  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      try {
        const natW = img.naturalWidth || 1280;
        const natH = img.naturalHeight || 800;
        const canvas = document.createElement('canvas');
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          resolve(opts.base64PNG);
          return;
        }

        const hasCrop = Boolean(opts.cropRect && opts.cropRect.width > 0.02 && opts.cropRect.height > 0.02);
        const sx = hasCrop ? Math.round(opts.cropRect!.x * natW) : 0;
        const sy = hasCrop ? Math.round(opts.cropRect!.y * natH) : 0;
        const sw = hasCrop ? Math.max(16, Math.round(opts.cropRect!.width * natW)) : natW;
        const sh = hasCrop ? Math.max(16, Math.round(opts.cropRect!.height * natH)) : natH;

        canvas.width = sw;
        canvas.height = sh;
        ctx.drawImage(img, sx, sy, sw, sh, 0, 0, sw, sh);

        if (opts.inspection) {
          const ins = opts.inspection;
          const scaleX = ins.viewport_width > 0 ? natW / ins.viewport_width : 1;
          const scaleY = ins.viewport_height > 0 ? natH / ins.viewport_height : 1;

          const rx = ins.rect.x * scaleX - sx;
          const ry = ins.rect.y * scaleY - sy;
          const rw = ins.rect.width * scaleX;
          const rh = ins.rect.height * scaleY;

          ctx.save();
          ctx.fillStyle = 'rgba(139, 82, 245, 0.16)';
          ctx.strokeStyle = '#8b52f5';
          ctx.lineWidth = Math.max(2, Math.round(2 * scaleX));
          ctx.fillRect(rx, ry, rw, rh);
          ctx.strokeRect(rx, ry, rw, rh);

          const px = ins.pin_x * scaleX - sx;
          const py = ins.pin_y * scaleY - sy;
          const radius = Math.max(12, Math.round(13 * scaleX));
          ctx.beginPath();
          ctx.arc(px, py, radius, 0, Math.PI * 2);
          ctx.fillStyle = '#8b52f5';
          ctx.fill();
          ctx.lineWidth = Math.max(2, Math.round(2.5 * scaleX));
          ctx.strokeStyle = '#ffffff';
          ctx.stroke();

          ctx.fillStyle = '#ffffff';
          ctx.font = `700 ${Math.round(12 * scaleX)}px -apple-system, BlinkMacSystemFont, sans-serif`;
          ctx.textAlign = 'center';
          ctx.textBaseline = 'middle';
          ctx.fillText('1', px, py + 0.5);
          ctx.restore();
        }

        const dataURL = canvas.toDataURL('image/png');
        resolve(dataURL.includes(',') ? dataURL.split(',')[1] : opts.base64PNG);
      } catch {
        resolve(opts.base64PNG);
      }
    };
    img.onerror = () => resolve(opts.base64PNG);
    img.src = `data:image/png;base64,${opts.base64PNG}`;
  });
}
