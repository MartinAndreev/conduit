import { afterEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { CrashBoundary, CrashScreen } from './crash-screen';

afterEach(() => vi.restoreAllMocks());

function Broken(): never {
  throw new TypeError("reading 'panels'");
}

it('says what happened instead of an empty window', () => {
  vi.spyOn(console, 'error').mockImplementation(() => {});
  render(
    <CrashBoundary locale="en">
      <Broken />
    </CrashBoundary>,
  );
  expect(screen.getByRole('heading')).toHaveTextContent("Conduit can't show this window");
  expect(screen.getByRole('alert')).toHaveTextContent("reading 'panels'");
});

it('loads the window again', () => {
  const onReload = vi.fn();
  render(<CrashScreen error={new Error('x')} locale="bg" onReload={onReload} />);
  fireEvent.click(screen.getByRole('button', { name: 'Зареди отново' }));
  expect(onReload).toHaveBeenCalledOnce();
});
