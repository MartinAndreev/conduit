import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { Callout } from './callout';
import { Card } from './card';
import { EmptyState } from './empty-state';
import { LoadingState, Spinner } from './spinner';

describe('Spinner and LoadingState', () => {
  it('hides the icon and announces the text', () => {
    const { container } = render(<Spinner />);
    expect(container.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');

    render(<LoadingState>Loading story…</LoadingState>);
    expect(screen.getByRole('status')).toHaveTextContent('Loading story…');
  });
});

describe('Callout', () => {
  it('interrupts only for a problem', () => {
    render(
      <>
        <Callout tone="danger">Failed</Callout>
        <Callout tone="success">Saved</Callout>
        <Callout tone="warning">Careful</Callout>
        <Callout>By the way</Callout>
      </>,
    );
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    expect(screen.getByRole('alert')).toHaveTextContent('Failed');
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(screen.getByRole('status')).toHaveTextContent('Saved');
  });

  it('has a dismiss button only when it can be dismissed', () => {
    const onDismiss = vi.fn();
    const { rerender } = render(<Callout tone="danger">Failed</Callout>);
    expect(screen.queryByRole('button')).not.toBeInTheDocument();

    rerender(
      <Callout tone="danger" onDismiss={onDismiss}>
        Failed
      </Callout>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });
});

describe('EmptyState and Card', () => {
  it('shows the title, the text and the action', () => {
    render(
      <EmptyState title="No chats" action={<button>New chat</button>}>
        Start one with your bots.
      </EmptyState>,
    );
    expect(screen.getByText('No chats')).toBeInTheDocument();
    expect(screen.getByText('Start one with your bots.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New chat' })).toBeInTheDocument();
  });

  it('gives the card look to another element', () => {
    render(
      <Card asChild variant="inset">
        <article>Comment</article>
      </Card>,
    );
    expect(screen.getByRole('article')).toHaveClass('border');
  });
});
