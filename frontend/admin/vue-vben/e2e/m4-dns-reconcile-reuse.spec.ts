import { readFile, writeFile } from 'node:fs/promises';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  m404ChooseRoot,
  m404Control,
  m404Data,
  m404Inspect,
  m404Login,
} from './m4-dns-reconcile-helpers';

const stage = process.env.CDN_M404_REUSE_STAGE;
if (stage !== 'capture' && stage !== 'verify')
  throw new Error('Use explicit M4-04 capture or verify stage');
const checkpoint = new URL(
  '../.cache/review/M4-04-final/ui-final-readback.json',
  import.meta.url,
);

test(`M4-04 ${stage === 'capture' ? 'capture final public readback checkpoint' : 'retained stores and renewed TLS preserve all DNS generations and effects'}`, async ({
  page,
}) => {
  await page.setViewportSize({ height: 1200, width: 1440 });
  const headers = await m404Login(page);
  const data = await m404Data();
  const response = await page.request.get('/api/admin/v1/dns-records', {
    headers,
  });
  expect(response.status()).toBe(200);
  const result = await response.json();
  expect(result.items).toHaveLength(5);
  const records = result.items.map((row: any) => ({
    desiredGeneration: row.desiredGeneration,
    fqdn: row.fqdn,
    id: row.id,
    intentGeneration: row.intentGeneration,
    lastError: row.lastError,
    operation: row.operation,
    providerRecordId: row.providerRecordId,
    readbackGeneration: row.readbackGeneration,
    rootDomainId: row.rootDomainId,
    taskId: row.taskId,
    taskStatus: row.taskStatus,
    writtenGeneration: row.writtenGeneration,
  }));
  records.sort((a: { id: string }, b: { id: string }) =>
    a.id.localeCompare(b.id),
  );
  for (const record of records) {
    expect(record.id).toMatch(/^[1-9]\d*$/);
    expect(record.rootDomainId).toBe(data.rootDomainId);
    expect(record.desiredGeneration).toMatch(/^[1-9]\d*$/);
    if (record.fqdn === data.foreignFqdn) {
      expect(record.taskStatus).toBe('CANCELLED');
      expect(record.providerRecordId || '').toBe('');
    } else {
      expect(record.taskStatus).toBe('SUCCEEDED');
      expect(record.desiredGeneration).toBe(record.readbackGeneration);
    }
  }
  const native = await m404Control(page.request, { operation: 'snapshot' });
  const actual = {
    native: {
      creates: native.creates,
      deletes: native.deletes,
      records: native.records,
      updates: native.updates,
      writeAttempts: native.writeAttempts,
    },
    records,
  };
  if (stage === 'capture') {
    await writeFile(checkpoint, `${JSON.stringify(actual, null, 2)}\n`, {
      flag: 'wx',
      mode: 0o600,
    });
  } else {
    const expected = JSON.parse(await readFile(checkpoint, 'utf8'));
    expect(actual).toEqual(expected);
    await page.goto('/admin/#/cdn/dns/reconcile');
    const reconciled = await m404ChooseRoot(page, data.rootDomainId);
    expect(
      reconciled.items.some((row: any) => row.classification === 'REPAIR_ADD'),
    ).toBe(false);
    expect(
      reconciled.items.find((row: any) => row.fqdn === data.foreignFqdn)
        .blockedReason,
    ).toBe('FOREIGN_RECORD');
    expect(
      reconciled.items.some((row: any) => row.fqdn === data.orphanFqdn),
    ).toBe(false);
    const after = await m404Control(page.request, { operation: 'snapshot' });
    expect(after.creates).toBe(native.creates);
    expect(after.updates).toBe(native.updates);
    expect(after.deletes).toBe(native.deletes);
    expect(after.writeAttempts).toBe(native.writeAttempts);
    await page.screenshot({
      animations: 'disabled',
      fullPage: true,
      path: '.cache/review/M4-04-final/ui-retained-reuse.png',
    });
    await m404Inspect(page, data.otherOrphanFqdn);
    await expect(page.getByTestId('dns-reconcile-confirm')).not.toBeChecked();
    await expect(page.getByTestId('dns-reconcile-apply')).toBeDisabled();
    await page.screenshot({
      animations: 'disabled',
      fullPage: true,
      path: '.cache/review/M4-04-final/ui-retained-orphan-full-object.png',
    });
  }
});
