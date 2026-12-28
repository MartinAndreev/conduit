import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { DaemonTransport } from '@/shared/api/http';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { ChatMarkdown } from './ChatMarkdown';

function renderWithProviders(ui: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <TooltipProvider>{ui}</TooltipProvider>
    </QueryClientProvider>,
  );
}

describe('ChatMarkdown', () => {
  it('renders headings, bold, inline code, blockquotes, lists, mentions, and fenced code blocks', () => {
    const md = [
      '### Summary',
      'Hello @architect, check **fakturirane.bg** and `inline_fn()`.',
      '',
      '> ⚠️ Уважаеми клиенти,',
      '> Благодарим ви за обратната връзка.',
      '',
      '- **#1:** First item',
      '- Second item',
      '',
      '```ts',
      'const ok = true;',
      '```',
    ].join('\n');

    const { container } = renderWithProviders(<ChatMarkdown content={md} />);
    expect(screen.getByText('Summary')).toBeInTheDocument();
    expect(screen.getByText('@architect')).toBeInTheDocument();
    expect(screen.getByText('fakturirane.bg').tagName).toBe('STRONG');
    expect(screen.getByText('inline_fn()').tagName).toBe('CODE');
    expect(container.querySelector('blockquote')).toBeInTheDocument();
    expect(container.querySelectorAll('li')).toHaveLength(2);
    expect(screen.getByText('const ok = true;')).toBeInTheDocument();
  });

  it('embeds ::conduit-visual directives inside sandboxed iframes and ignores fenced directives', async () => {
    const requestMock = vi.fn().mockResolvedValue({
      id: 'vis_0123456789abcdef',
      revision: 'rev-1',
      title: 'Architecture Diagram',
      kind: 'diagram',
      html: '<div class="diagram">Hello visual</div>',
      has_local_images: false,
      size_bytes: 42,
      created_at: new Date().toISOString(),
    });
    const transport = {
      request: requestMock,
    } as unknown as DaemonTransport;

    const md = [
      'Here is the visual:',
      '::conduit-visual{id="vis_0123456789abcdef" title="Architecture Diagram"}',
      '',
      '```text',
      '::conduit-visual{id="vis_fedcba9876543210" title="Inside Code Fence"}',
      '```',
    ].join('\n');

    const { container } = renderWithProviders(<ChatMarkdown content={md} transport={transport} />);
    expect(screen.getByText('Architecture Diagram')).toBeInTheDocument();

    await waitFor(() => {
      const iframe = container.querySelector('iframe');
      expect(iframe).toBeInTheDocument();
      expect(iframe?.getAttribute('sandbox')).toBe('allow-scripts');
      expect(iframe?.getAttribute('referrerpolicy')).toBe('no-referrer');
      expect(iframe?.getAttribute('srcdoc')).toContain('Hello visual');
    });

    // Directive inside fenced code block stays literal code, never fetched.
    expect(requestMock).toHaveBeenCalledTimes(1);
    expect(requestMock).toHaveBeenCalledWith('GET', '/api/v1/visuals/vis_0123456789abcdef');
    expect(screen.getByText('::conduit-visual{id="vis_fedcba9876543210" title="Inside Code Fence"}')).toBeInTheDocument();
  });

  it('renders GFM pipe tables with inline markdown inside cells', () => {
    const md = [
      '| Област | Оценка | Защо |',
      '|---|---:|---|',
      '| Граници | 8.5 | Чисти правила (`DecideBotHop`) |',
      '| Go тестове | **8.5** | Пуска се с `-race` |',
    ].join('\n');

    const { container } = renderWithProviders(<ChatMarkdown content={md} />);
    expect(container.querySelector('table')).toBeInTheDocument();
    expect(container.querySelectorAll('thead th')).toHaveLength(3);
    expect(container.querySelectorAll('tbody tr')).toHaveLength(2);
    expect(screen.getByText('DecideBotHop').tagName).toBe('CODE');
    expect(screen.getByText('-race').tagName).toBe('CODE');
  });

  it('highlights @mentions inside parentheses and quotes without highlighting email addresses', () => {
    renderWithProviders(
      <ChatMarkdown content={'Kyle (@kyle) and "@tester", email dev@example.com.'} />,
    );
    const kyleBadge = screen.getByText('@kyle');
    expect(kyleBadge.tagName).toBe('SPAN');
    expect(kyleBadge.className).toContain('bg-primary/20');

    const testerBadge = screen.getByText('@tester');
    expect(testerBadge.tagName).toBe('SPAN');
    expect(testerBadge.className).toContain('bg-primary/20');

    expect(screen.queryByText('@example')).not.toBeInTheDocument();
  });

  it('preserves file:// and https:// links via SmartLink', () => {
    renderWithProviders(
      <ChatMarkdown
        content={'Inspect [server.go](file:///Users/dev/app/server.go#L12-L20) and [Docs](https://example.com/docs).'}
      />,
    );
    const fileLink = screen.getByRole('link', { name: 'server.go' });
    expect(fileLink).toHaveAttribute('href', 'file:///Users/dev/app/server.go#L12-L20');
    const webLink = screen.getByRole('link', { name: 'Docs' });
    expect(webLink).toHaveAttribute('href', 'https://example.com/docs');
  });
});
