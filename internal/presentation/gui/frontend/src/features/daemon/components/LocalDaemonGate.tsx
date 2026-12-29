import type { ReactNode } from 'react';
import { useLocalDaemon } from '../hooks/useLocalDaemon';
import { LocalDaemonScreen } from './LocalDaemonScreen';

/** Draws Conduit when there is a daemon of the same version, and says what is wrong when there is not. */
export function LocalDaemonGate({ children }: { children: ReactNode }) {
  const { status, screen, start, restart, openAnyway } = useLocalDaemon();
  if (!screen) return children;
  return (
    <LocalDaemonScreen
      screen={screen}
      status={status}
      locale={status?.locale ?? 'en'}
      onStart={() => start()}
      onRestart={() => restart()}
      onOpenAnyway={openAnyway}
    />
  );
}
