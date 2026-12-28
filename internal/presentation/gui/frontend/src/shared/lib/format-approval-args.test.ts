import { describe, expect, it } from 'vitest';
import { formatApprovalArgsForDisplay } from './format-approval-args';

describe('formatApprovalArgsForDisplay', () => {
  it('decodes HTML-escaped JSON characters like && and < > cleanly', () => {
    const raw = '{"command":"git status \\u0026\\u0026 git diff \\u003e /tmp/a"}';
    const formatted = formatApprovalArgsForDisplay(raw);
    expect(formatted).toContain('"command":"git status && git diff > /tmp/a"');
  });

  it('preserves literal backslash-u sequences inside JSON strings', () => {
    const raw = '{"note":"literal \\\\u0026 sequence"}';
    const formatted = formatApprovalArgsForDisplay(raw);
    expect(formatted).toContain('literal \\\\u0026 sequence');
  });

  it('falls back to raw text on invalid JSON', () => {
    expect(formatApprovalArgsForDisplay('not-json')).toBe('not-json');
    expect(formatApprovalArgsForDisplay('')).toBe('{}');
  });
});
