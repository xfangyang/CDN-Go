import { readFile } from 'node:fs/promises';
import process from 'node:process';

export default async function trustM405() {
  const value = JSON.parse(
    await readFile(
      new URL('../.cache/review/M4-05-final/ui/runtime.json', import.meta.url),
      'utf8',
    ),
  ) as { masterCAFile: string };
  if (!value.masterCAFile.includes('/M4-05-final/ui/'))
    throw new Error('M4-05 owned TEST ONLY CA required');
  process.env.NODE_EXTRA_CA_CERTS = value.masterCAFile;
}
