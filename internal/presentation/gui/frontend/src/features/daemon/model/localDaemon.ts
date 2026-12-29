import type { LocalDaemonDTO } from '@/shared/api/types';

/** `outdated` can be fixed with a restart, `newer` can't: the older version must not take the data back. */
export type DaemonScreen = 'starting' | 'outdated' | 'newer' | 'failed';

export function daemonScreen(status: LocalDaemonDTO | undefined): DaemonScreen | null {
  switch (status?.state) {
    case 'ready':
      return null;
    case 'other_version':
      return status.can_restart ? 'outdated' : 'newer';
    case 'failed':
      return 'failed';
    default:
      return 'starting';
  }
}

export const daemonSamples = {
  starting: { state: 'starting', app_version: '0.9.1', can_restart: false },
  outdated: {
    state: 'other_version',
    app_version: '0.9.1',
    daemon_version: '0.9.0',
    can_restart: true,
    work: { agents: 2, terminals: 1 },
  },
  idle: {
    state: 'other_version',
    app_version: '0.9.1',
    daemon_version: '0.9.0',
    can_restart: true,
    work: { agents: 0, terminals: 0 },
  },
  outdatedWithoutWork: { state: 'other_version', app_version: '0.9.1', daemon_version: '0.0.0-dev', can_restart: true },
  newer: { state: 'other_version', app_version: '0.9.1', daemon_version: '0.10.0', can_restart: false },
  failed: {
    state: 'failed',
    app_version: '0.9.1',
    can_restart: false,
    problem: 'not_started',
    detail: 'start daemon: open catalog: the database is damaged',
    log_file: '/Users/me/.conduit/daemon.log',
  },
  noProgram: {
    state: 'failed',
    app_version: '0.9.1',
    can_restart: false,
    problem: 'no_program',
    log_file: '/Users/me/.conduit/daemon.log',
  },
} satisfies Record<string, LocalDaemonDTO>;

/** One version when the window and its daemon have the same, as they should. */
export function versionLine(windowVersion: string | undefined, daemonVersion: string | undefined): string {
  if (!windowVersion || windowVersion === daemonVersion) return daemonVersion ? `v${daemonVersion}` : '';
  return `Window v${windowVersion} · Daemon ${daemonVersion ? `v${daemonVersion}` : '—'}`;
}
