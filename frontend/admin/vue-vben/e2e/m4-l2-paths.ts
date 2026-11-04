import { resolve } from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';

export const m406Final = resolve(
  process.env.CDN_M406_FINAL_DIR ||
    fileURLToPath(new URL('../.cache/review/M4-06-final', import.meta.url)),
);
if (!m406Final.endsWith('/M4-06-final'))
  throw new Error('M4-06 owned final directory required');
