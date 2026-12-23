import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClientProvider } from '@tanstack/react-query';
import { App } from './App';
import { createAppQueryClient } from '@/shared/lib/query-client';
import { applyStoredAppearancePrefs } from '@/shared/lib/appearance';
import './index.css';

applyStoredAppearancePrefs();

const queryClient = createAppQueryClient();

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <App />
    </QueryClientProvider>
  </StrictMode>,
);
