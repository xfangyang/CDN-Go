import process from 'node:process';

import { defineConfig } from '@vben/vite-config';

export default defineConfig(async () => ({
  application: { devtools: false, nitroMock: false, print: false },
  vite: {
    base: '/',
    server: {
      host: '127.0.0.1',
      proxy: {
        '/api': {
          changeOrigin: true,
          target: process.env.CDN_E2E_MASTER_API || 'https://localhost:443',
        },
      },
      strictPort: true,
    },
  },
}));
