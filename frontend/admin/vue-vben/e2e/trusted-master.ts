import { readFile } from 'node:fs/promises';
import process from 'node:process';

// Workers start after global setup, so Node loads both temporary local roots at startup.
export default async function trustTemporaryCAs() {
  const runtime = JSON.parse(
    await readFile(
      new URL('../.cache/m0-02/runtime.json', import.meta.url),
      'utf8',
    ),
  ) as { masterCAFile: string };
  if (!runtime.masterCAFile) throw new Error('Missing temporary master CA');
  process.env.NODE_EXTRA_CA_CERTS = runtime.masterCAFile;
}
