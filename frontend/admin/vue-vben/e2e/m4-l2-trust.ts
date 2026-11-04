import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { m406Final } from './m4-l2-paths';

export default async function trustM406() {
  const runtime = JSON.parse(
    await readFile(join(m406Final, 'ui/runtime.json'), 'utf8'),
  ) as { masterCAFile: string };
  if (!runtime.masterCAFile.startsWith(`${m406Final}/ui/`))
    throw new Error('M4-06 owned TEST ONLY CA required');
  process.env.NODE_EXTRA_CA_CERTS = runtime.masterCAFile;
}
