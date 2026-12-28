import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { MarkdownPreview } from './MarkdownPreview';

const view = (content: string, onOpenFile?: (path: string) => void) =>
  render(
    <TooltipProvider>
      <MarkdownPreview content={content} onOpenFile={onOpenFile} />
    </TooltipProvider>,
  );

describe('MarkdownPreview', () => {
  it('opens [[file:]] references, with any characters in the path', () => {
    const onOpenFile = vi.fn();
    view('See [[file: src/__init__ (1)*.py ]] and `[[file:literal]]`', onOpenFile);
    fireEvent.click(screen.getByRole('button', { name: 'src/__init__ (1)*.py' }));
    expect(onOpenFile).toHaveBeenCalledWith('src/__init__ (1)*.py');
    expect(screen.getByText('[[file:literal]]').tagName).toBe('CODE');
  });

  it('marks web links, and shows other addresses as written', () => {
    const { container } = view('[web](https://e.com) [doc](./a.md) ![pic](https://e.com/p.png)');
    expect(screen.getByRole('link', { name: 'web ↗' })).toHaveAttribute('href', 'https://e.com');
    expect(container).toHaveTextContent('[doc](./a.md)');
    expect(container).toHaveTextContent('!pic ↗');
    expect(container.querySelector('img')).toBeNull();
  });

  it('keeps quote lines apart and does not read indented or underlined text as something else', () => {
    const { container } = view('> one\n> two\n\ntitle\n---\n\n    indented');
    expect(container.querySelectorAll('blockquote p')).toHaveLength(2);
    expect(container.querySelector('h2, pre')).toBeNull();
    expect(container.querySelector('hr')).not.toBeNull();
  });

  it('draws checklists, highlighted code and the empty hint', () => {
    const { container, unmount } = view('- [x] done\n- [ ] open\n\n```ts\nconst a = 1;\n```');
    expect(screen.getByText('done').closest('span.line-through')).not.toBeNull();
    expect(container.querySelector('input')).toBeNull();
    expect(container.querySelector('.hljs-keyword')).toHaveTextContent('const');
    unmount();
    view('  \n');
    expect(screen.getByText(/Start writing Markdown/)).toBeInTheDocument();
  });
});
