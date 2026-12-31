import type { DaemonTransport } from '@/shared/api/http';
import type { UpdateStatusDTO } from '@/shared/api/types';

/** States for stories and tests. */
const upToDate: UpdateStatusDTO = {
  current_version: '0.8.1',
  development: false,
  automatic: true,
  checking: false,
  checked_at: '2026-09-28T09:30:00Z',
  progress: { phase: 'idle', downloaded: 0, total: 0 },
  running_turns: 0,
  open_terminals: 0,
  seen_news: '0.8.1',
};

const available: UpdateStatusDTO = {
  ...upToDate,
  offer: {
    version: '0.9.0',
    notes:
      '## New\n\n- The footer shows the version\n- Plugins can be [installed from Git](https://github.com/MartinAndreev/conduit)\n\n## Fixed\n\n- The terminal keeps its size\n\n![picture](https://example.com/picture.png)',
    page_url: 'https://github.com/MartinAndreev/conduit/releases/tag/v0.9.0',
    published_at: '2026-09-27T12:00:00Z',
    size: 42_000_000,
  },
};

const failed: UpdateStatusDTO = {
  ...available,
  progress: { phase: 'failed', downloaded: 0, total: 0, problem: 'checksum', detail: 'the file has another checksum' },
};

export const updateSamples = {
  upToDate,
  available,
  failed,
  checking: { ...upToDate, checking: true },
  withAgents: { ...available, running_turns: 3, open_terminals: 2 },
  downloading: { ...available, progress: { phase: 'downloading', downloaded: 17_800_000, total: 42_000_000 } },
  verifying: { ...available, progress: { phase: 'verifying', downloaded: 0, total: 0 } },
  ready: { ...available, running_turns: 3, open_terminals: 2, progress: { phase: 'ready', downloaded: 0, total: 0 } },
  restarting: { ...available, progress: { phase: 'restarting', downloaded: 0, total: 0 } },
  failedAfterRestart: { ...failed, offer: undefined, progress: { ...failed.progress, problem: 'not_started', detail: undefined } },
  offline: { ...upToDate, check_problem: 'offline' },
  fromSource: {
    ...available,
    current_version: '0.0.0-dev+1a2b3c4',
    development: true,
    offer: { ...available.offer!, manual_reason: 'source_build' },
  },
  manual: { ...available, offer: { ...available.offer!, manual_reason: 'not_writable' } },
} satisfies Record<string, UpdateStatusDTO>;

/** A daemon that always has this status. */
export function updatesTransport(status: UpdateStatusDTO): DaemonTransport {
  return { request: async () => status } as unknown as DaemonTransport;
}
