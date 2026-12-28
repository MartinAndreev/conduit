import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { LinkActionsProvider, parseFileLink, resolveRelativeWorkspacePath } from '@/shared/lib/linkActions';
import { SmartLink } from './link-hover-popover';

describe('parseFileLink & resolveRelativeWorkspacePath', () => {
  it('parses file:// URLs with line ranges and URL-encoded spaces', () => {
    const parsed = parseFileLink('file:///Users/dev/my%20app/src/main.go#L12-L24');
    expect(parsed).toEqual({
      rawHref: 'file:///Users/dev/my%20app/src/main.go#L12-L24',
      filePath: '/Users/dev/my app/src/main.go',
      line: 12,
      endLine: 24,
      col: undefined,
    });
    expect(resolveRelativeWorkspacePath('/Users/dev/my app/src/main.go', ['/Users/dev/my app'])).toBe(
      'src/main.go',
    );
  });
});

describe('SmartLink hover popovers & modifiers', () => {
  afterEach(() => {
    vi.useRealTimers();
    delete window.go;
  });

  it('shows file hover popover and supports Cmd / Shift+Cmd clicks', () => {
    vi.useFakeTimers();
    const openEditor = vi.fn();
    const openLocal = vi.fn().mockResolvedValue(undefined);
    const reveal = vi.fn().mockResolvedValue(undefined);
    const openSettings = vi.fn();
    window.go = {
      main: {
        App: {
          OpenLocalPath: openLocal,
          RevealInFileManager: reveal,
        },
      },
    };

    render(
      <LinkActionsProvider
        value={{
          workspaceRoots: ['/Users/dev/repo'],
          onOpenFileInEditor: openEditor,
          onOpenLinkSettings: openSettings,
        }}
      >
        <SmartLink href="file:///Users/dev/repo/internal/foo.go#L42">foo.go:42</SmartLink>
      </LinkActionsProvider>,
    );

    const link = screen.getByRole('link', { name: 'foo.go:42' });
    fireEvent.mouseEnter(link);
    act(() => {
      vi.advanceTimersByTime(160);
    });

    expect(screen.getByRole('dialog', { name: 'File link actions' })).toBeTruthy();
    expect(screen.getByText('Open file')).toBeTruthy();
    expect(screen.getByText('Open with default app')).toBeTruthy();

    // Cmd+Click opens in Conduit Code Editor at line 42
    fireEvent.click(link, { metaKey: true });
    expect(openEditor).toHaveBeenCalledWith('internal/foo.go', 42, undefined);

    // Shift+Cmd+Click opens with OS default app
    fireEvent.click(link, { metaKey: true, shiftKey: true });
    expect(openLocal).toHaveBeenCalledWith('/Users/dev/repo/internal/foo.go');
  });

  it('shows web hover popover and supports System Browser, Conduit Browser, and Open in new tab', () => {
    vi.useFakeTimers();
    const openExternal = vi.fn().mockResolvedValue(undefined);
    const openConduitBrowser = vi.fn();
    window.go = {
      main: {
        App: {
          OpenExternalURL: openExternal,
        },
      },
    };

    render(
      <LinkActionsProvider
        value={{
          workspaceRoots: [],
          onOpenInConduitBrowser: openConduitBrowser,
        }}
      >
        <SmartLink href="https://example.com/docs">Docs</SmartLink>
      </LinkActionsProvider>,
    );

    const link = screen.getByRole('link', { name: 'Docs' });
    fireEvent.mouseEnter(link);
    act(() => {
      vi.advanceTimersByTime(160);
    });

    expect(screen.getByRole('dialog', { name: 'Web link actions' })).toBeTruthy();
    expect(screen.getByText('System Browser')).toBeTruthy();
    expect(screen.getByText('Conduit Browser')).toBeTruthy();

    // Click "Open in new tab"
    fireEvent.click(screen.getByText('Open in new tab'));
    expect(openConduitBrowser).toHaveBeenCalledWith('https://example.com/docs', { newTab: true });

    // Shift+Cmd+Click opens in Conduit Browser
    fireEvent.click(link, { metaKey: true, shiftKey: true });
    expect(openConduitBrowser).toHaveBeenCalledWith('https://example.com/docs', { newTab: false });

    // Cmd+Click opens in System Browser
    fireEvent.click(link, { metaKey: true });
    expect(openExternal).toHaveBeenCalledWith('https://example.com/docs');
  });
});
