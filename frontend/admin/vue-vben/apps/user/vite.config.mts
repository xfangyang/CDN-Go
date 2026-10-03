import { defineConfig } from '@vben/vite-config';

export default defineConfig(async () => ({
  application: { devtools: false, nitroMock: false, print: false },
  vite: {
    base: '/',
    server: { host: '127.0.0.1', strictPort: true },
  },
}));
