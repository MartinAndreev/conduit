import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { mockBots } from '@/shared/test/mock-data';
import { AnnotationComposerModal } from './AnnotationComposerModal';

describe('AnnotationComposerModal', () => {
  it('starts in the note, and Escape closes the mention list before the dialog', () => {
    Element.prototype.scrollIntoView ??= () => {};
    const onClose = vi.fn();
    render(
      <AnnotationComposerModal
        mode="screenshot"
        url="http://localhost:5173"
        viewportWidth={1280}
        viewportHeight={800}
        screenshotBase64=""
        bots={mockBots}
        groups={[]}
        canSendToChat
        onSendToChat={() => undefined}
        onClose={onClose}
      />,
    );
    const note = screen.getByRole('textbox');
    expect(note).toHaveFocus();

    fireEvent.change(note, { target: { value: '@', selectionStart: 1 } });
    expect(screen.getByRole('listbox', { name: 'Annotation mention suggestions' })).toBeInTheDocument();
    fireEvent.keyDown(note, { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();

    fireEvent.keyDown(note, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
