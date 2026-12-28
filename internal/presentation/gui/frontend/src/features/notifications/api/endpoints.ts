import type { DaemonTransport } from '@/shared/api/http';
import type { ApprovalCardDTO, NotificationDTO } from '@/shared/api/types';

export function createNotificationQueries(transport: DaemonTransport) {
  return {
    listApprovals: (projectId?: string) => {
      const params = new URLSearchParams();
      if (projectId) params.set('project_id', projectId);
      return transport.request<{ approvals: ApprovalCardDTO[] }>('GET', `/api/v1/approvals?${params}`);
    },
    listNotifications: (projectId?: string) => {
      const params = new URLSearchParams();
      if (projectId) params.set('project_id', projectId);
      return transport.request<{ notifications: NotificationDTO[] }>('GET', `/api/v1/notifications?${params}`);
    },
  };
}

export function createNotificationCommands(transport: DaemonTransport) {
  return {
    approveCard: (approvalId: string) =>
      transport.request<unknown>('POST', `/api/v1/approvals/${encodeURIComponent(approvalId)}/approve`, {
        decided_by: 'human',
      }),
    dismissCard: (approvalId: string, reason = 'dismissed_in_ui') =>
      transport.request<unknown>('POST', `/api/v1/approvals/${encodeURIComponent(approvalId)}/dismiss`, {
        decided_by: 'human',
        reason,
      }),
    markNotificationRead: (notificationId: string) =>
      transport.request<NotificationDTO>('POST', `/api/v1/notifications/${encodeURIComponent(notificationId)}/read`),
    dismissNotification: (notificationId: string) =>
      transport.request<NotificationDTO>('POST', `/api/v1/notifications/${encodeURIComponent(notificationId)}/dismiss`),
  };
}
