import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClientProvider } from '@tanstack/react-query';
import { App } from './App';
import { LocalDaemonGate } from '@/features/daemon';
import { CrashBoundary } from '@/shared/ui/crash-screen';
import { ToastViewport } from '@/shared/ui/toast';
import { createAppQueryClient } from '@/shared/lib/query-client';
import { applyStoredAppearancePrefs } from '@/shared/lib/appearance';
import './index.css';

applyStoredAppearancePrefs();

// Register the minimal network-first PWA service worker on HTTP/HTTPS origins
// (e.g. Tailscale Mobile PWA) while skipping Wails desktop custom schemes.
if (
  typeof window !== 'undefined' &&
  'serviceWorker' in navigator &&
  (window.location.protocol === 'https:' || window.location.protocol === 'http:')
) {
  window.addEventListener('load', () => {
    void navigator.serviceWorker
      .register('/sw.js')
      .then((reg) => {
        document.addEventListener('visibilitychange', () => {
          if (document.visibilityState === 'visible') {
            void reg.update().catch(() => {});
          }
        });
      })
      .catch(() => {
        // Optional PWA registration; ignore in dev/restricted contexts.
      });
  });
}

const queryClient = createAppQueryClient();

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <CrashBoundary locale="en">
        <LocalDaemonGate>
          <App />
        </LocalDaemonGate>
      </CrashBoundary>
      <ToastViewport />
    </QueryClientProvider>
  </StrictMode>,
);
