import { readFile } from 'node:fs/promises';
import process from 'node:process';

export default async function trustM403() {
  const value = JSON.parse(
    await readFile(
      new URL('../.cache/review/M4-03-final/ui/runtime.json', import.meta.url),
      'utf8',
    ),
  ) as { masterCAFile: string };
  if (!value.masterCAFile.includes('/M4-03-final/ui/'))
    throw new Error('M4-03 owned temporary CA required');
  process.env.NODE_EXTRA_CA_CERTS = value.masterCAFile;
}
