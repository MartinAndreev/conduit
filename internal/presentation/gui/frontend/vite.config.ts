import path from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

// The components that a plugin panel may use. The daemon embeds the same file.
const panelui = path.resolve(__dirname, '../../../plugins/panelui');

// The clips of the release posts. The "What is new" dialog has the same ones.
const media = path.resolve(__dirname, '../../../../website/public/media');

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
      '@panelui': panelui,
      '@media': media,
    },
  },
  build: {
    outDir: path.resolve(__dirname, '../views/dist'),
    emptyOutDir: true,
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['react', 'react-dom', 'lucide-react'],
        },
      },
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    fs: { allow: ['.', panelui, media] },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/shared/test/setup.ts'],
  },
});
