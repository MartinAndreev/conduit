import { beforeAll, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TooltipProvider } from '@/shared/ui/tooltip';
import { StoryViewerDrawer } from './StoryViewerDrawer';
import type { KanbanBoardCardDTO, PMStoryDetailDTO } from '../api/types';

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
});

function renderWithProviders(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>{ui}</TooltipProvider>
    </QueryClientProvider>,
  );
}

const baseCard: KanbanBoardCardDTO = {
  id: 'ext:linear:CON-18',
  project_id: 'proj-1',
  project_name: 'conduit-go',
  source: 'linear',
  key: 'CON-18',
  title: 'Official PM provider plugins',
  status: 'in_progress',
  status_label: 'In Progress',
  priority: 2,
  position: 100,
  external_provider: 'linear',
  external_id: 'CON-18',
  created_at: '2026-12-24T10:00:00Z',
  updated_at: '2026-12-24T10:00:00Z',
};

describe('StoryViewerDrawer (CON-18)', () => {
  it('renders Linear story comments and posts inline comments cleanly', async () => {
    const onSubmit = vi.fn().mockResolvedValue(undefined);
    const detail: PMStoryDetailDTO = {
      provider: 'linear',
      plugin_id: 'conduit.linear',
      project_id: 'proj-1',
      story: {
        id: 'uuid-18',
        key: 'CON-18',
        title: 'Official PM provider plugins',
        description: 'Build unified **Story Viewer**.',
        status: 'In Progress',
        status_kind: 'in_progress',
      },
      comments: [
        {
          id: 'c-1',
          story_id: 'uuid-18',
          author: 'Martin',
          body: 'Please verify Spec Kit tasks.md too.',
          created_at: '2026-12-24T10:30:00Z',
        },
      ],
    };

    renderWithProviders(
      <StoryViewerDrawer
        open
        card={baseCard}
        staticDetail={detail}
        onClose={() => {}}
        onSubmitCommentOverride={onSubmit}
      />,
    );

    expect(screen.getByText('Please verify Spec Kit tasks.md too.')).toBeInTheDocument();
    const textarea = screen.getByLabelText('Story comment');
    fireEvent.change(textarea, { target: { value: 'Verified and passing!' } });
    fireEvent.click(screen.getByRole('button', { name: /Post Comment/i }));

    await waitFor(() => expect(onSubmit).toHaveBeenCalledWith('Verified and passing!'));
    await waitFor(() => expect((textarea as HTMLTextAreaElement).value).toBe(''));
  });

  it('renders GitHub Spec Kit tasks.md progress and toggles task items', async () => {
    const onToggle = vi.fn().mockResolvedValue(undefined);
    const specCard: KanbanBoardCardDTO = {
      ...baseCard,
      id: 'ext:speckit:specs/020',
      source: 'speckit',
      key: 'SPEC-020',
      external_provider: 'speckit',
      external_id: 'specs/020',
    };
    const specDetail: PMStoryDetailDTO = {
      provider: 'speckit',
      plugin_id: 'conduit.speckit',
      project_id: 'proj-1',
      story: {
        id: 'specs/020',
        key: 'SPEC-020',
        title: '020 Kanban & Plugins',
        description: 'Spec description',
        status: 'In Progress',
        status_kind: 'in_progress',
      },
      comments: [],
      spec_tasks: {
        total: 2,
        done: 1,
        in_progress: 0,
        percent: 50,
        items: [
          { index: 0, line: 1, text: 'Implement Linear adapter', status: 'done' },
          { index: 1, line: 2, text: 'Implement Spec Kit viewer', status: 'pending' },
        ],
      },
    };

    renderWithProviders(
      <StoryViewerDrawer
        open
        card={specCard}
        staticDetail={specDetail}
        onClose={() => {}}
        onToggleSpecTaskOverride={onToggle}
      />,
    );

    expect(screen.getByTestId('speckit-tasks-progress')).toBeInTheDocument();
    expect(screen.getByText('1/2 (50%)')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Implement Spec Kit viewer/i }));
    await waitFor(() => expect(onToggle).toHaveBeenCalledWith(1, true));
  });

  it('shows explicit comments_error alert and resets draft when switching stories', () => {
    const detailWithErr: PMStoryDetailDTO = {
      provider: 'clickup',
      plugin_id: 'conduit.clickup',
      project_id: 'proj-1',
      story: {
        id: 'cu-1',
        key: 'CU-1',
        title: 'ClickUp task',
        status: 'In Progress',
        status_kind: 'in_progress',
      },
      comments: [],
      comments_error: 'rate limit exceeded',
      rate_limit: { provider: 'clickup', daily_limit: 100, daily_used: 100 },
    };

    const { rerender } = renderWithProviders(
      <StoryViewerDrawer
        open
        card={{ ...baseCard, source: 'clickup', external_provider: 'clickup', external_id: 'cu-1', key: 'CU-1' }}
        staticDetail={detailWithErr}
        onClose={() => {}}
        onSubmitCommentOverride={async () => {}}
      />,
    );

    expect(screen.getByRole('alert')).toHaveTextContent('Could not load comments');
    expect(screen.queryByText(/No comments yet/i)).not.toBeInTheDocument();

    const textarea = screen.getByLabelText('Story comment') as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: 'Draft on CU-1' } });
    expect(textarea.value).toBe('Draft on CU-1');

    // Switch to another story -> draft MUST reset cleanly!
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    rerender(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <StoryViewerDrawer
            open
            card={{ ...baseCard, id: 'ext:linear:CON-19', external_id: 'CON-19', key: 'CON-19' }}
            staticDetail={null}
            onClose={() => {}}
            onSubmitCommentOverride={async () => {}}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    );

    expect((screen.getByLabelText('Story comment') as HTMLTextAreaElement).value).toBe('');
  });
});
