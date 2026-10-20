import process from 'node:process';

import { defineConfig } from '@vben/vite-config';

export default defineConfig(async () => {
  return {
    application: {},
    vite: {
      build: {
        rollupOptions: {
          external: (id: string) => {
            // vue-query-devtools v6 引入 jiti，导致生产构建失败
            // devtools 通过动态 import 加载，生产环境不需要打包
            return (
              id.includes('@tanstack/vue-query-devtools') || id.includes('jiti')
            );
          },
        },
      },
      server: {
        // 开发态安全响应头。X-Frame-Options/HSTS/CSP 仅在生产 nginx 生效——
        // DENY 会阻断 vue-devtools 等开发期同源 iframe，HSTS/CSP 依赖 HTTPS。
        headers: {
          'Referrer-Policy': 'strict-origin-when-cross-origin',
          'X-Content-Type-Options': 'nosniff',
        },
        proxy: {
          '/api': {
            changeOrigin: true,
            target: process.env.CDN_E2E_MASTER_API || 'https://localhost:443',
            ws: true,
          },
          '/events': {
            changeOrigin: true,
            target: process.env.CDN_E2E_MASTER_API || 'https://localhost:443',
          },
        },
      },
    },
  };
});
