import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ApprovalCardDTO, NotificationDTO } from '@/shared/api/types';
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

  it('shows the query of a plugin tool line by line, and no way to allow it always', () => {
    show({
      tool_name: 'plugin__acme_database__execute',
      canonical_args_json: JSON.stringify({ sql: 'DELETE FROM users\nWHERE id = 1' }),
    });
    expect(screen.getByText(/DELETE FROM users/).textContent).toBe('DELETE FROM users\nWHERE id = 1');
    expect(screen.queryByText('Always allow')).toBeNull();
  });

  it('supports Mark all as read and Clear all for notifications', () => {
    const onMarkRead = vi.fn();
    const onDismissNotification = vi.fn();
    const notifications: NotificationDTO[] = [
      {
        id: 'n1',
        kind: 'approval',
        severity: 'info',
        title: 'First unread',
        body: 'Body 1',
        created_at: new Date().toISOString(),
      },
      {
        id: 'n2',
        kind: 'approval',
        severity: 'info',
        title: 'Already read',
        body: 'Body 2',
        read_at: new Date().toISOString(),
        created_at: new Date().toISOString(),
      },
    ];

    render(
      <NotificationsView
        approvals={[]}
        notifications={notifications}
        onApproveCard={vi.fn()}
        onDismissCard={vi.fn()}
        onMarkRead={onMarkRead}
        onDismissNotification={onDismissNotification}
        locale="en"
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Mark all as read/i }));
    expect(onMarkRead).toHaveBeenCalledTimes(1);
    expect(onMarkRead).toHaveBeenCalledWith('n1');

    fireEvent.click(screen.getByRole('button', { name: /Clear all/i }));
    expect(onDismissNotification).toHaveBeenCalledTimes(2);
    expect(onDismissNotification).toHaveBeenCalledWith('n1');
    expect(onDismissNotification).toHaveBeenCalledWith('n2');
  });
});
