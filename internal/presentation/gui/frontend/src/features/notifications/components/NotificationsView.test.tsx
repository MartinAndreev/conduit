import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ApprovalCardDTO } from '@/shared/api/types';
import { mockApprovals } from '@/shared/test/mock-data';
import { NotificationsView } from './NotificationsView';

const show = (card: Partial<ApprovalCardDTO>) =>
  render(
    <NotificationsView
      approvals={[{ ...mockApprovals[0], status: 'pending', canonical_args_json: '{"raw":"args"}', ...card }]}
      notifications={[]}
      onApproveCard={vi.fn()}
      onDismissCard={vi.fn()}
      onMarkRead={vi.fn()}
      onDismissNotification={vi.fn()}
      locale="en"
    />,
  );

describe('NotificationsView approval cards', () => {
  it('shows a harness request as its command, without internal names', () => {
    show({ tool_name: 'conduit_harness_permission', summary: 'Run command: make deploy' });
    expect(screen.getByText('Run command: make deploy')).toBeInTheDocument();
    expect(screen.getByText('permission')).toBeInTheDocument();
    expect(screen.queryByText(/conduit_harness_permission|raw/)).toBeNull();
  });

  it('keeps the exact arguments of a Conduit tool', () => {
    show({ tool_name: 'conduit_pm_update' });
    expect(screen.getByText('conduit_pm_update')).toBeInTheDocument();
    expect(screen.getByText('{"raw":"args"}')).toBeInTheDocument();
  });
});
