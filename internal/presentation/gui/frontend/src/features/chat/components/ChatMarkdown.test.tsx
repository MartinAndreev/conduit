import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ChatMarkdown } from './ChatMarkdown';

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

    const { container } = render(<ChatMarkdown content={md} />);
    expect(screen.getByText('Summary')).toBeInTheDocument();
    expect(screen.getByText('@architect')).toBeInTheDocument();
    expect(screen.getByText('fakturirane.bg').tagName).toBe('STRONG');
    expect(screen.getByText('inline_fn()').tagName).toBe('CODE');
    expect(container.querySelector('blockquote')).toBeInTheDocument();
    expect(container.querySelectorAll('li')).toHaveLength(2);
    expect(screen.getByText('const ok = true;')).toBeInTheDocument();
  });
});
