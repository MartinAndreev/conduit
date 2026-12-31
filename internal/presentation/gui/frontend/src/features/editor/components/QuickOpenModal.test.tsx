import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { DaemonTransport } from '@/shared/api/http';
import { QuickOpenModal } from './QuickOpenModal';
import { detectDocumentMeta, fuzzyScorePath } from '../lib/editorCache';

describe('editorCache helpers', () => {
  it('detects spaces(2), spaces(4), tabs and CRLF', () => {
    expect(detectDocumentMeta('{\n  "a": 1\n}\n', 'package.json')).toEqual({
      indentMode: 'spaces',
      tabSize: 2,
      eol: 'LF',
    });
    expect(detectDocumentMeta('def f():\n    return 1\n', 'main.py')).toEqual({
      indentMode: 'spaces',
      tabSize: 4,
      eol: 'LF',
    });
    expect(detectDocumentMeta('package main\r\n\tfunc main() {}\r\n', 'main.go')).toEqual({
      indentMode: 'tabs',
      tabSize: 4,
      eol: 'CRLF',
    });
  });

  it('ranks basename prefix higher than deep fuzzy subsequence', () => {
    const exact = fuzzyScorePath('src/features/editor/QuickOpenModal.tsx', 'QuickOpen');
    const loose = fuzzyScorePath('src/q/u/i/c/k/o/p/e/n.ts', 'QuickOpen');
    expect(exact).toBeGreaterThan(loose);
    expect(fuzzyScorePath('src/app/App.tsx', 'zzzz')).toBe(-1);
  });
});

describe('QuickOpenModal', () => {
  it('loads file index, filters by query, and supports :line jump', async () => {
    const request = vi.fn().mockResolvedValue({
      root_path: '/repo',
      files: ['README.md', 'internal/app/lsp/service.go', 'src/App.tsx'],
    });
    const transport = { request } as unknown as DaemonTransport;
    const onSelectFile = vi.fn();
    const onOpenChange = vi.fn();

    render(
      <QuickOpenModal
        open
        onOpenChange={onOpenChange}
        transport={transport}
        projectId="proj-1"
        onSelectFile={onSelectFile}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText('service.go')).toBeInTheDocument();
    });

    const input = screen.getByLabelText('Quick Open file search');
    fireEvent.change(input, { target: { value: 'service.go:' } });
    expect(screen.getByText('service.go')).toBeInTheDocument();
    fireEvent.change(input, { target: { value: 'service.go:42' } });
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onSelectFile).toHaveBeenCalledWith('internal/app/lsp/service.go', 42);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});
