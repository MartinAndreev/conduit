import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { Tree, type TreeItem, type TreeProps } from './tree';

const items: TreeItem[] = [
  {
    id: 'src',
    label: 'src',
    children: [
      { id: 'src/app.ts', label: 'app.ts' },
      { id: 'src/main.ts', label: 'main.ts' },
    ],
  },
  { id: 'docs', label: 'docs', expandable: true },
  { id: 'README.md', label: 'README.md' },
];

function Example(props: Partial<TreeProps>) {
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  return (
    <Tree
      aria-label="Files"
      items={items}
      expandedIds={expanded}
      onExpandedChange={(id, open) =>
        setExpanded((current) => new Set(open ? [...current, id] : [...current].filter((other) => other !== id)))
      }
      {...props}
    />
  );
}

const row = (name: string) => screen.getByRole('treeitem', { name: new RegExp(`^${name}`) });
const press = (key: string) => fireEvent.keyDown(document.activeElement!, { key });

describe('Tree', () => {
  it('describes its rows and has one tab stop', () => {
    render(<Example selectedId="README.md" />);
    expect(row('src')).toHaveAttribute('aria-expanded', 'false');
    expect(row('README.md')).not.toHaveAttribute('aria-expanded');
    expect(row('README.md')).toHaveAttribute('aria-selected', 'true');
    expect(row('docs')).toHaveAttribute('aria-posinset', '2');
    expect(row('docs')).toHaveAttribute('aria-setsize', '3');
    expect(screen.getAllByRole('treeitem').filter((item) => item.tabIndex === 0)).toEqual([row('README.md')]);
  });

  it('opens, walks and closes with the arrows', () => {
    render(<Example />);
    act(() => row('src').focus());
    press('ArrowRight');
    expect(row('src')).toHaveAttribute('aria-expanded', 'true');
    expect(row('app.ts')).toHaveAttribute('aria-level', '2');
    press('ArrowRight');
    expect(row('app.ts')).toHaveFocus();
    press('ArrowDown');
    expect(row('main.ts')).toHaveFocus();
    press('ArrowLeft');
    expect(row('src')).toHaveFocus();
    press('ArrowLeft');
    expect(screen.queryByRole('treeitem', { name: 'app.ts' })).not.toBeInTheDocument();
    press('End');
    expect(row('README.md')).toHaveFocus();
    press('Home');
    expect(row('src')).toHaveFocus();
  });

  it('selects a leaf and only opens a branch', () => {
    const onSelect = vi.fn();
    render(<Example onSelect={onSelect} />);
    fireEvent.click(row('src'));
    expect(onSelect).not.toHaveBeenCalled();
    act(() => row('app.ts').focus());
    press('Enter');
    expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ id: 'src/app.ts' }));
  });

  it('selects a branch that is selectable, and opens it by its arrow', () => {
    const onSelect = vi.fn();
    render(<Example onSelect={onSelect} items={[{ ...items[0], selectable: true }]} />);
    fireEvent.click(row('src'));
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(row('src')).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(row('src').firstElementChild!);
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(row('src')).toHaveAttribute('aria-expanded', 'true');
  });

  it('shows which branches are loaded by its owner', () => {
    render(<Example loadingIds={new Set(['docs'])} />);
    expect(row('docs')).toHaveAttribute('aria-busy', 'true');
    expect(row('src')).not.toHaveAttribute('aria-busy');
  });

  function Renaming({ onRename }: Pick<TreeProps, 'onRename'>) {
    const [renamingId, setRenamingId] = useState<string>();
    const [name, setName] = useState('README.md');
    return (
      <Example
        items={[items[0], { id: name, label: name }]}
        renamingId={renamingId}
        onRenamingChange={setRenamingId}
        onRename={async (item, next) => {
          const id = await onRename!(item, next);
          if (id) setName(id);
          return id;
        }}
      />
    );
  }
  const field = () => screen.getByRole<HTMLInputElement>('textbox');

  it('renames in place with F2 and keeps the focus on the row', async () => {
    const onRename = vi.fn(async (_item: TreeItem, name: string) => name);
    render(<Renaming onRename={onRename} />);
    act(() => row('README.md').focus());
    press('F2');
    expect(field()).toHaveFocus();
    expect(field().value.slice(field().selectionStart!, field().selectionEnd!)).toBe('README');
    fireEvent.change(field(), { target: { value: 'GUIDE.md' } });
    press('s'); // Letters are for the field and not for the search in the tree.
    expect(field()).toHaveFocus();
    await act(async () => void press('Enter'));
    expect(onRename).toHaveBeenCalledWith(expect.objectContaining({ id: 'README.md' }), 'GUIDE.md');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(row('GUIDE.md')).toHaveFocus();
  });

  it('cancels a rename with Escape or by leaving, and stays open after a failure', async () => {
    const onRename = vi.fn(async () => undefined);
    render(<Renaming onRename={onRename} />);
    act(() => row('README.md').focus());
    press('F2');
    press('Escape');
    expect(row('README.md')).toHaveFocus();
    press('F2');
    act(() => row('src').focus());
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(row('src')).toHaveFocus();
    expect(onRename).not.toHaveBeenCalled();
    act(() => row('README.md').focus());
    press('F2');
    fireEvent.change(field(), { target: { value: 'taken.md' } });
    await act(async () => void press('Enter'));
    expect(field()).toHaveFocus();
    expect(field().value).toBe('taken.md');
  });

  it('leaves F2 alone when nothing can be renamed', () => {
    render(<Example />);
    act(() => row('src').focus());
    press('F2');
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('goes to a row by typing its name', () => {
    render(<Example />);
    act(() => row('src').focus());
    press('r');
    press('e');
    expect(row('README.md')).toHaveFocus();
  });

  it('loads a branch once when it opens, and again after a failure', async () => {
    const onLoadChildren = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(undefined);
    render(<Example onLoadChildren={onLoadChildren} />);
    fireEvent.click(row('src'));
    expect(onLoadChildren).not.toHaveBeenCalled();

    fireEvent.click(row('docs'));
    expect(row('docs')).toHaveAttribute('aria-busy', 'true');
    expect(await screen.findByText('Could not load')).toBeInTheDocument();

    fireEvent.click(row('docs'));
    expect(onLoadChildren).toHaveBeenCalledTimes(1);
    await act(async () => {
      fireEvent.click(row('docs'));
    });
    expect(onLoadChildren).toHaveBeenCalledTimes(2);
    expect(screen.queryByText('Could not load')).not.toBeInTheDocument();
  });
});
