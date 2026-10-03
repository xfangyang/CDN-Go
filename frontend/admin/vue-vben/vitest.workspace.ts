import { defineWorkspace } from 'vitest/config';

export default defineWorkspace([
  'vitest.config.ts',
  'apps/user/vitest.config.ts',
  'apps/license/vitest.config.ts',
]);
