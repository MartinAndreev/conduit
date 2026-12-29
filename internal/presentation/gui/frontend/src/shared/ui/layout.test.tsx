import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { Code } from './code';
import { Collapsible } from './collapsible';
import { Grid, Row, Stack } from './layout';
import { Link } from './link';
import { Progress } from './primitives';
import { Heading, Text } from './text';

describe('layout and text', () => {
  it('turns named props into classes', () => {
    const { container } = render(
      <>
        <Stack gap="lg">a</Stack>
        <Row justify="between" wrap>
          b
        </Row>
        <Grid columns={3} gap="xs">
          c
        </Grid>
        <Text tone="danger" weight="bold" truncate inline>
          d
        </Text>
        <Progress value={140} tone="success" />
      </>,
    );
    const [stack, row, grid, text, progress] = Array.from(container.children);
    expect(stack).toHaveClass('flex-col', 'gap-4');
    expect(row).toHaveClass('flex-row', 'justify-between', 'flex-wrap', 'items-center');
    expect(grid).toHaveClass('grid-cols-3', 'gap-1');
    expect(text.tagName).toBe('SPAN');
    expect(text).toHaveClass('text-destructive', 'font-bold', 'truncate');
    expect(progress).toHaveAttribute('aria-valuenow', '100');
    expect(progress.firstChild).toHaveClass('bg-success');
  });

  it('uses the heading element of its level', () => {
    render(<Heading level={3}>Title</Heading>);
    expect(screen.getByRole('heading', { level: 3 })).toHaveTextContent('Title');
  });
});

describe('Code', () => {
  it('copies a block and says so, in the chosen language', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    render(
      <Code block locale="bg">
        {'a\nb'}
      </Code>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Копирай' }));
    expect(writeText).toHaveBeenCalledWith('a\nb');
    await waitFor(() => expect(screen.getByRole('button', { name: 'Копирано' })).toBeInTheDocument());
  });

  it('has no button inline', () => {
    render(<Code>x</Code>);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
});

describe('Collapsible', () => {
  it('opens and closes from its title', () => {
    render(<Collapsible title="More">Body</Collapsible>);
    expect(screen.queryByText('Body')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'More' }));
    expect(screen.getByText('Body')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'More' })).toHaveAttribute('aria-expanded', 'true');
  });
});

describe('Link', () => {
  it('opens http, https and mailto through the callback only', () => {
    const onOpen = vi.fn();
    render(
      <>
        <Link href="https://example.com/a" onOpen={onOpen}>
          web
        </Link>
        <Link href="mailto:a@b.c" onOpen={onOpen}>
          mail
        </Link>
      </>,
    );
    expect(fireEvent.click(screen.getByRole('link', { name: 'web' }))).toBe(false);
    fireEvent.click(screen.getByRole('link', { name: 'mail' }));
    expect(onOpen.mock.calls).toEqual([['https://example.com/a'], ['mailto:a@b.c']]);
  });

  it.each(['javascript:alert(1)', 'java\nscript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', '/local', '//host'])(
    'shows %j as plain text',
    (href) => {
      render(
        <Link href={href} onOpen={() => {}}>
          label
        </Link>,
      );
      expect(screen.queryByRole('link')).not.toBeInTheDocument();
      expect(screen.getByText('label')).toBeInTheDocument();
    },
  );
});
