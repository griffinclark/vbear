import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { notices } from './notices.js';

export default defineConfig({
  plugins: [react(), notices()],
  server: { port: 5173, strictPort: true },
  preview: { port: 4173, strictPort: true },
  test: {
    environment: 'jsdom',
    setupFiles: './src/test/setup.js',
    css: true,
    exclude: ['tests/**', '**/node_modules/**', '**/dist/**'],
  },
});
