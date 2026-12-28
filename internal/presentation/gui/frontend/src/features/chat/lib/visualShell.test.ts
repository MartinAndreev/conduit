import { describe, expect, it } from 'vitest';
import {
  buildVisualCSP,
  buildVisualSrcDoc,
  createHeightGovernor,
  hasVisualDirective,
  parseVisualDirectiveLine,
  VISUAL_MAX_HEIGHT,
  VISUAL_MIN_HEIGHT,
} from './visualShell';

describe('visualShell', () => {
  it('parses valid ::conduit-visual directives and rejects malformed ones', () => {
    expect(
      parseVisualDirectiveLine('::conduit-visual{id="vis_0123456789abcdef" title="Latency \\"Q4\\" Chart"}'),
    ).toEqual({
      id: 'vis_0123456789abcdef',
      title: 'Latency "Q4" Chart',
    });

    expect(parseVisualDirectiveLine('::conduit-visual{id="../escape" title="Bad"}')).toBeNull();
    expect(parseVisualDirectiveLine('::conduit-visual{id="vis_1234567890abcdef"} trailing')).toBeNull();
    expect(parseVisualDirectiveLine('plain text')).toBeNull();
  });

  it('ignores directives inside fenced code blocks when scanning', () => {
    const insideFence = '```md\n::conduit-visual{id="vis_0123456789abcdef" title="Example"}\n```';
    expect(hasVisualDirective(insideFence)).toBe(false);

    const outsideFence = 'Look at this:\n::conduit-visual{id="vis_0123456789abcdef" title="Example"}';
    expect(hasVisualDirective(outsideFence)).toBe(true);
  });

  it('builds strict nonce-only CSP when external origins are disallowed (local images)', () => {
    const strictCsp = buildVisualCSP({ allowExternalOrigins: false, nonce: 'deadbeef' });
    expect(strictCsp).toContain("script-src 'nonce-deadbeef';");
    expect(strictCsp).not.toContain("script-src 'unsafe-inline'");
    expect(strictCsp).not.toContain('cdn.jsdelivr.net');
    expect(strictCsp).toContain("connect-src 'none'");

    const standardCsp = buildVisualCSP({ allowExternalOrigins: true, nonce: 'deadbeef' });
    expect(standardCsp).toContain('https://cdn.jsdelivr.net');
    expect(standardCsp).toContain("connect-src 'none'");
  });

  it('wraps HTML fragments with base, CSP, theme CSS, and shell bootstrap script', () => {
    const doc = buildVisualSrcDoc({
      html: '<div id="app">Hello</div>',
      channel: 'chan123',
      nonce: 'nonce456',
      theme: { colorScheme: 'dark', css: ':root { --primary: #8b5cf6; }' },
      allowExternalOrigins: true,
    });
    expect(doc).toContain('<base href="about:srcdoc">');
    expect(doc).toContain('http-equiv="Content-Security-Policy"');
    expect(doc).toContain('nonce="nonce456"');
    expect(doc).toContain('conduit-visual-height');
    expect(doc).toContain('<div id="app">Hello</div>');
  });

  it('clamps iframe height and latches runaway resize loops', () => {
    const gov = createHeightGovernor();
    expect(gov.accept(20, 1000)).toBe(VISUAL_MIN_HEIGHT);
    expect(gov.accept(99999, 1010)).toBe(VISUAL_MAX_HEIGHT);

    const loopGov = createHeightGovernor();
    let accepted = 0;
    for (let i = 1; i <= 25; i++) {
      const res = loopGov.accept(260 + i * 20, 2000 + i * 10);
      if (res !== null) accepted++;
    }
    expect(accepted).toBeLessThan(15);
  });
});
