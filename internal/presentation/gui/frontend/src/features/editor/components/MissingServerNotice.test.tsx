import { beforeEach, describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { MissingServerNotice } from './MissingServerNotice';

const zls = { id: 'zls', name: 'Zig (zls)', installHint: 'brew install zls' };

describe('MissingServerNotice', () => {
  beforeEach(() => window.localStorage.clear());

  it('says how to install the server', () => {
    render(<MissingServerNotice locale="bg" server={zls} />);
    expect(screen.getByText('Zig (zls)')).toBeInTheDocument();
    expect(screen.getByText('brew install zls')).toBeInTheDocument();
    expect(screen.getByText(/не е инсталиран/)).toBeInTheDocument();
  });

  it('says nothing about installing when the way is not known', () => {
    render(<MissingServerNotice locale="en" server={{ ...zls, installHint: '' }} />);
    expect(screen.queryByText(/To install it/)).toBeNull();
  });

  it('stays closed for the same server in the next file, but not for another server', () => {
    const { unmount } = render(<MissingServerNotice locale="en" server={zls} />);
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByText('Zig (zls)')).toBeNull();
    unmount();

    const { rerender } = render(<MissingServerNotice locale="en" server={zls} />);
    expect(screen.queryByText('Zig (zls)')).toBeNull();
    rerender(<MissingServerNotice locale="en" server={{ ...zls, id: 'gopls', name: 'Go (gopls)' }} />);
    expect(screen.getByText('Go (gopls)')).toBeInTheDocument();
  });
});
