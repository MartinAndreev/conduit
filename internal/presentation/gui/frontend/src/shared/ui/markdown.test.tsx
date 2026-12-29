import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Markdown } from './markdown';

describe('Markdown', () => {
  it('never turns raw HTML into elements', () => {
    const content = '<img src=x onerror=alert(1)>\n\ntext <script>alert(1)</script> <iframe src="https://e.com"></iframe>';
    for (const variant of ['message', 'document'] as const) {
      const { container, unmount } = render(<Markdown variant={variant} content={content} />);
      expect(container.querySelector('img, script, iframe')).toBeNull();
      expect(container).toHaveTextContent('<script>alert(1)</script>');
      unmount();
    }
  });

  it('opens only safe links, and loads no image unless the caller draws it', () => {
    const onOpenLink = vi.fn();
    const { container } = render(
      <Markdown
        content={'[ok](https://e.com) [bad](javascript:alert(1)) ![pic](https://e.com/p.png)'}
        onOpenLink={onOpenLink}
      />,
    );
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getAllByRole('link').map((a) => a.textContent)).toEqual(['ok', 'pic']);
    fireEvent.click(screen.getByRole('link', { name: 'ok' }));
    expect(onOpenLink).toHaveBeenCalledWith('https://e.com/');
  });

  it('keeps the elements of earlier text while more streams in', () => {
    // New slot functions on every render must not remount anything.
    const view = (content: string) => (
      <Markdown content={content} renderText={(c) => c} renderLink={({ children }) => <b>{children}</b>} />
    );
    const { container, rerender } = render(view('```\na\n```'));
    const button = screen.getByRole('button');
    rerender(view('```\na\n```\n\nmore'));
    expect(screen.getByRole('button')).toBe(button);
    expect(container).toHaveTextContent('more');
  });
});
