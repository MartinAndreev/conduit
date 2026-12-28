import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ApprovalArguments } from './approval-arguments';

const show = (tool_name: string, canonical_args_json: string) =>
  render(<ApprovalArguments card={{ tool_name, canonical_args_json }} locale="en" />).container;

describe('ApprovalArguments', () => {
  it('shows the query of a plugin tool with its real line breaks', () => {
    const sql = 'DELETE FROM users\nWHERE name = "a" AND id \u003c 5';
    const view = show('plugin__acme_database__execute', JSON.stringify({ sql, connection: 'Staging', limit: '5' }));
    const values = Array.from(view.querySelectorAll('pre')).map((node) => node.textContent);
    expect(values).toEqual([sql, 'Staging', '"5"']);
    expect(screen.getByText('sql')).toBeInTheDocument();
  });

  it.each(['plugin__acme__x', 'pluginx__acme_0123456789ab'])('never rounds a number of %s', (tool) => {
    const json = '{"id":12345678901234567890}';
    expect(show(tool, json)).toHaveTextContent(json);
  });

  it.each([
    ['many lines', Array(40).fill('SELECT 1;').join('\n'), 1],
    ['one long line', 'x'.repeat(5000), 1],
    ['a short text', 'SELECT 1;', 0],
  ])('says to scroll only when it does not fit: %s', (_name, sql, hints) => {
    show('plugin__acme__x', JSON.stringify({ sql }));
    expect(screen.queryAllByText(/Scroll in the box/)).toHaveLength(hints);
  });

  it('keeps the arguments of a Conduit tool as they are', () => {
    expect(show('conduit_pm_update', '{"a":"b\\nc"}')).toHaveTextContent('{"a":"b\\nc"}');
  });
});
