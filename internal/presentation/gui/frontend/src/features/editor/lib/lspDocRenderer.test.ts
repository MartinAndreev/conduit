import { describe, expect, it, vi } from 'vitest';
import { buildDocCardDOM, buildSignatureHelpDOM } from './lspDocRenderer';

describe('lspDocRenderer', () => {
  it('renders syntax-highlighted code header, real dividers (no literal ---), inline code, and safe links', () => {
    const openSpy = vi.fn().mockResolvedValue(undefined);
    window.go = { main: { App: { OpenExternalURL: openSpy } } };

    const md = [
      '```go',
      'func Println(a ...any) (n int, err error)',
      '```',
      '',
      '---',
      '',
      'Writes `a` with **spaces** to stdout.',
      '',
      '---',
      '',
      '[`fmt.Println` on pkg.go.dev](https://pkg.go.dev/fmt#Println)',
      '',
      'Blocked: [bad](javascript:alert(1))',
    ].join('\n');

    const el = buildDocCardDOM('', md, 'go');

    // Top fenced block becomes syntax-highlighted header
    expect(el.querySelector('.conduit-lsp-code-header .hljs-keyword')?.textContent).toBe('func');
    // Literal --- must be converted to styled divider, not rendered as text
    expect(el.textContent).not.toContain('---');
    expect(el.querySelectorAll('.conduit-lsp-divider').length).toBe(1);
    // Inline code and bold
    expect(el.querySelector('.conduit-lsp-inline-code')?.textContent).toBe('a');
    expect(el.querySelector('.conduit-lsp-strong')?.textContent).toBe('spaces');
    // Safe https link allowed, javascript: protocol blocked
    const links = Array.from(el.querySelectorAll('a'));
    expect(links).toHaveLength(1);
    expect(links[0].href).toBe('https://pkg.go.dev/fmt#Println');
    expect(links[0].textContent).toContain('fmt.Println on pkg.go.dev');

    // Clicking the link invokes Wails native OpenExternalURL
    links[0].click();
    expect(openSpy).toHaveBeenCalledWith('https://pkg.go.dev/fmt#Println');
    delete window.go;
  });

  it('highlights active parameter in signature help and displays parameter counter', () => {
    const el = buildSignatureHelpDOM({
      label: 'bind(thisArg: any, ...argArray: any[]): any',
      documentation: 'Creates a bound function with the specified initial parameters.',
      active_parameter: 0,
      parameters: [
        { label: 'thisArg: any', documentation: 'Target `this` value.' },
        { label: '...argArray: any[]', documentation: 'Bound arguments.' },
      ],
    });

    expect(el.querySelector('.conduit-lsp-sig-active-param')?.textContent).toBe('thisArg: any');
    expect(el.querySelector('.conduit-lsp-sig-counter')?.textContent).toBe('1/2');
    expect(el.querySelector('.conduit-lsp-param-doc .conduit-lsp-inline-code')?.textContent).toBe('this');
    expect(el.textContent).toContain('Creates a bound function');
  });

  it('renders clickable local workspace go-to-definition footer when definition is local', () => {
    const onOpenDefinition = vi.fn();
    const loc = {
      uri: 'file:///repo/internal/app/approvals/service.go',
      path: 'internal/app/approvals/service.go',
      external: false,
      range: { start: { line: 41, character: 5 }, end: { line: 41, character: 12 } },
    };
    const el = buildDocCardDOM('', '```go\ntype Service struct{}\n```', 'go', {
      definition: loc,
      onOpenDefinition,
    });

    const btn = el.querySelector<HTMLButtonElement>('.conduit-lsp-def-btn');
    expect(btn).not.toBeNull();
    expect(btn?.textContent).toContain('internal/app/approvals/service.go:42');
    btn?.click();
    expect(onOpenDefinition).toHaveBeenCalledWith(loc);
  });
});
