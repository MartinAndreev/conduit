import type { LocalDaemonDTO } from '@/shared/api/types';

const EVENT = 'daemon:local';

/** Only the desktop window can start a daemon. A page in a browser came from one that runs. */
export function hasLocalDaemonBridge(): boolean {
  return Boolean(window.go?.main?.App?.LocalDaemon);
}

export async function readLocalDaemon(): Promise<LocalDaemonDTO> {
  return window.go!.main!.App!.LocalDaemon!();
}

export function onLocalDaemonChange(listener: (status: LocalDaemonDTO) => void): () => void {
  return window.runtime?.EventsOn?.(EVENT, (raw) => listener(raw as LocalDaemonDTO)) ?? (() => {});
}

export async function startLocalDaemon(): Promise<void> {
  await window.go?.main?.App?.StartLocalDaemon?.();
}

export async function restartLocalDaemon(): Promise<void> {
  await window.go?.main?.App?.RestartLocalDaemon?.();
}
