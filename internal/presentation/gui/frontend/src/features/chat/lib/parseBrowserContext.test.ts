import { describe, expect, it } from 'vitest';
import { splitBrowserContext } from './parseBrowserContext';

describe('splitBrowserContext', () => {
  it('returns regular messages untouched', () => {
    const res = splitBrowserContext('@architect здравей, провери PR #37');
    expect(res.note).toBe('@architect здравей, провери PR #37');
    expect(res.browserContext).toBeNull();
  });

  it('splits human note from browser element annotation packet', () => {
    const body = [
      '@architect Виждаш ли това?',
      '',
      '> **Browser Element Annotation** · `https://fakturirane.bg/` · Viewport `1072×698`',
      '',
      '- **Selector:** `div.alert`',
      '- **Bounds:** `980×246` at `(46, 92)` · Pin `(203, 103)`',
      '',
      '```html',
      '<div class="alert">Hello</div>',
      '```',
    ].join('\n');

    const res = splitBrowserContext(body);
    expect(res.note).toBe('@architect Виждаш ли това?');
    expect(res.browserContext).not.toBeNull();
    expect(res.browserContext?.kind).toBe('annotation');
    expect(res.browserContext?.host).toBe('fakturirane.bg');
    expect(res.browserContext?.viewport).toBe('1072×698');
    expect(res.browserContext?.selector).toBe('div.alert');
    expect(res.browserContext?.raw).toContain('```html');
  });

  it('handles screenshot packet with empty note', () => {
    const body = '> **Browser Screenshot** · `http://localhost:3000/dashboard` · Viewport `1280×800`';
    const res = splitBrowserContext(body);
    expect(res.note).toBe('');
    expect(res.browserContext?.kind).toBe('screenshot');
    expect(res.browserContext?.host).toBe('localhost:3000');
  });
});
