import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DaemonTransport } from '@/shared/api/http';
import type { RetentionSnapshotDTO } from '@/shared/api/types';
import { StorageRetentionPanel, formatStorageBytes } from './StorageRetentionPanel';

const MOCK_SNAPSHOT: RetentionSnapshotDTO = {
  policy: {
    enabled: true,
    event_journal_days: 14,
    sessions_days: 30,
    notifications_days: 30,
    telemetry_days: 60,
    activity_traces_days: 30,
    vacuum_after_purge: true,
  },
  defaults: {
    enabled: true,
    event_journal_days: 14,
    sessions_days: 30,
    notifications_days: 30,
    telemetry_days: 60,
    activity_traces_days: 30,
    vacuum_after_purge: true,
  },
  stats: {
    db_path: '/Users/test/.conduit/conduit.db',
    db_file_bytes: 19 * 1024 * 1024,
    wal_file_bytes: 3 * 1024 * 1024,
    total_bytes: 22 * 1024 * 1024,
    freelist_bytes: 512 * 1024,
    activity_traces_bytes: 1360 * 1024,
    activity_traces_rows: 70,
    size_method: 'dbstat',
    measured_at: '2026-12-30T13:00:00Z',
    tables: [
      {
        name: 'event_journal',
        label: 'Agent Event Journal',
        category: 'event_journal',
        row_count: 14121,
        size_bytes: 16 * 1024 * 1024,
        purgeable: true,
      },
      {
        name: 'memory_records',
        label: 'Project Memory Records',
        category: 'protected',
        row_count: 5,
        size_bytes: 12 * 1024,
        purgeable: false,
      },
    ],
  },
};

function renderWithQuery(ui: React.ReactElement) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>);
}

describe('StorageRetentionPanel', () => {
  it('formats byte values cleanly', () => {
    expect(formatStorageBytes(0)).toBe('0 B');
    expect(formatStorageBytes(512)).toBe('512 B');
    expect(formatStorageBytes(1536)).toBe('1.5 KB');
    expect(formatStorageBytes(16 * 1024 * 1024)).toBe('16.0 MB');
  });

  it('renders table sizes, updates retention days, and triggers manual purge', async () => {
    const request = vi.fn(async (method: string, path: string, body?: unknown) => {
      if (method === 'GET' && path === '/api/v1/storage/retention') {
        return MOCK_SNAPSHOT;
      }
      if (method === 'PUT' && path === '/api/v1/storage/retention') {
        return {
          ...MOCK_SNAPSHOT,
          policy: body as RetentionSnapshotDTO['policy'],
        };
      }
      if (method === 'POST' && path === '/api/v1/storage/retention/purge') {
        return {
          result: {
            ran_at: '2026-12-30T13:05:00Z',
            duration_ms: 42,
            event_journal_deleted: 12000,
            sessions_deleted: 0,
            dispatch_intents_deleted: 0,
            context_manifests_deleted: 0,
            notifications_deleted: 0,
            approvals_deleted: 0,
            telemetry_deleted: 0,
            verifications_deleted: 0,
            activity_traces_cleared: 0,
            total_affected: 12000,
            vacuum_ran: true,
            bytes_before: 22 * 1024 * 1024,
            bytes_after: 4 * 1024 * 1024,
            bytes_reclaimed: 18 * 1024 * 1024,
          },
          stats: MOCK_SNAPSHOT.stats,
        };
      }
      throw new Error(`unexpected request: ${method} ${path}`);
    });
    const transport = { request } as unknown as DaemonTransport;

    renderWithQuery(<StorageRetentionPanel transport={transport} />);

    await waitFor(() => {
      expect(screen.getByText('event_journal')).toBeTruthy();
    });
    expect(screen.getByText('22.0 MB')).toBeTruthy();
    expect(screen.getByText('16.0 MB')).toBeTruthy();
    expect(screen.getByText('Auto-purge · 14d')).toBeTruthy();
    expect(screen.getByText('Protected')).toBeTruthy();

    // Edit event_journal retention days and save.
    const input = screen.getByLabelText('Agent Event Journal') as HTMLInputElement;
    fireEvent.change(input, { target: { value: '7' } });
    fireEvent.click(screen.getByRole('button', { name: /save/i }));

    await waitFor(() => {
      expect(request).toHaveBeenCalledWith(
        'PUT',
        '/api/v1/storage/retention',
        expect.objectContaining({ event_journal_days: 7 }),
      );
    });

    // Click Purge & Compact Now.
    fireEvent.click(screen.getByRole('button', { name: /purge & compact now/i }));
    await waitFor(() => {
      expect(request).toHaveBeenCalledWith('POST', '/api/v1/storage/retention/purge', {});
    });
  });
});
