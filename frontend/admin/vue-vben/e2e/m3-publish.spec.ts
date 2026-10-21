import { Buffer } from 'node:buffer';
import {
  createHash,
  createHmac,
  createPublicKey,
  randomBytes,
  verify,
} from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { request as httpsRequest } from 'node:https';
import { dirname, join } from 'node:path';
import { gunzipSync } from 'node:zlib';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login, responseStatus } from './m2-helpers';

const nodeId = '9007199254742093';
interface MachineIdentity {
  config_public_key: string;
  credential: string;
  node_id: string;
}
// Machine payloads use a Node TLS client so Playwright never records credentials or configuration bytes.
async function machine(
  path: string,
  identity: MachineIdentity,
  value?: object,
) {
  const runtime = await readRuntime();
  const ca = await readFile(runtime.masterCAFile);
  const body = value ? JSON.stringify(value) : '';
  const method = value ? 'POST' : 'GET';
  const nonce = randomBytes(16).toString('hex');
  const timestamp = Math.floor(Date.now() / 1000).toString();
  const url = new URL(path, runtime.masterCommunicationURL);
  const input = [
    method,
    url.pathname,
    timestamp,
    nonce,
    createHash('sha256').update(body).digest('hex'),
  ].join('\n');
  const signature = createHmac(
    'sha256',
    Buffer.from(identity.credential, 'base64'),
  )
    .update(input)
    .digest('hex');
  return new Promise<{
    body: Buffer;
    headers: Record<string, string | string[] | undefined>;
    status: number;
  }>((resolve, reject) => {
    const request = httpsRequest(
      url,
      {
        ca,
        headers: {
          'Content-Length': Buffer.byteLength(body).toString(),
          'Content-Type': 'application/json',
          'X-Node-Id': identity.node_id,
          'X-Nonce': nonce,
          'X-Signature': signature,
          'X-Timestamp': timestamp,
        },
        method,
        timeout: 30_000,
      },
      (response) => {
        const chunks: Buffer[] = [];
        response.on('data', (chunk: Buffer) => chunks.push(chunk));
        response.on('error', reject);
        response.on('end', () =>
          resolve({
            body: Buffer.concat(chunks),
            headers: response.headers,
            status: response.statusCode || 0,
          }),
        );
      },
    );
    request.on('error', reject);
    request.on('timeout', () =>
      request.destroy(new Error('TEST ONLY machine request timeout')),
    );
    request.end(body);
  });
}
async function machineStatus(
  path: string,
  identity: MachineIdentity,
  value: object,
) {
  const response = await machine(path, identity, value);
  return response.status;
}
async function download(identity: MachineIdentity, version: string) {
  const reply = await machine(`/agent/v1/configs/${version}`, identity);
  expect(reply.status).toBe(200);
  expect(reply.headers['cache-control']).toBe('no-store');
  const sha = createHash('sha256').update(reply.body).digest('hex');
  expect(sha === reply.headers['x-config-sha256']).toBe(true);
  const signed = [
    'cdn-go/config/v1',
    identity.node_id,
    version,
    '1',
    sha,
    reply.body.length.toString(),
  ].join('\n');
  const publicKey = createPublicKey({
    format: 'der',
    key: Buffer.concat([
      Buffer.from('302a300506032b6570032100', 'hex'),
      Buffer.from(identity.config_public_key, 'base64'),
    ]),
    type: 'spki',
  });
  expect(
    verify(
      null,
      Buffer.from(signed),
      publicKey,
      Buffer.from(String(reply.headers['x-config-signature']), 'base64url'),
    ),
  ).toBe(true);
  const config = JSON.parse(
    gunzipSync(reply.body, { maxOutputLength: 4 << 20 }).toString(),
  );
  expect(config.node.id === identity.node_id).toBe(true);
  expect(
    config.sites.length === 0 && Object.keys(config.digests).length === 12,
  ).toBe(true);
}
test('M3-03 real outbox publication displays loading empty error failed and applied states', async ({
  page,
}) => {
  test.setTimeout(90_000);
  const runtime = await readRuntime();
  const identity = JSON.parse(
    await readFile(
      join(dirname(runtime.binaryDirectory), 'test-only-m303-agent.json'),
      'utf8',
    ),
  ) as MachineIdentity;
  const session = await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  const loaded = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname ===
      `/api/admin/v1/nodes/${nodeId}/publication`,
  );
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/nodes/${nodeId}/publication`, async (route) => {
    await held;
    await route.continue();
  });
  await page
    .locator(`[data-testid="node-publication-${nodeId}"]:visible`)
    .click();
  await expect(page.getByTestId('publish-loading')).toBeVisible();
  release();
  await loaded;
  await page.unroute(`**/nodes/${nodeId}/publication`);
  await expect(page.getByTestId('publish-empty')).toBeVisible();
  await expect(page.getByTestId('publish-status')).toHaveText('已保存');
  await page.route(`**/nodes/${nodeId}/publication`, (route) =>
    route.abort('failed'),
  );
  await page.getByTestId('publish-refresh').click();
  await expect(page.getByTestId('publish-error')).toBeVisible();
  await page.unroute(`**/nodes/${nodeId}/publication`);
  await page.getByTestId('publish-load-retry').click();
  await expect(page.getByTestId('publish-empty')).toBeVisible();
  // A real business edit, not a direct build hook, wakes the already-open machine long poll.
  const poll = machine('/agent/v1/tasks?wait=25&known_version=0', identity);
  const detail = await page.request.get(`/api/admin/v1/nodes/${nodeId}`, {
    headers: { Authorization: `Bearer ${session.access_token}` },
  });
  expect(detail.status()).toBe(200);
  const node = await detail.json();
  const changed = await page.request.put(`/api/admin/v1/nodes/${nodeId}`, {
    data: {
      data: { name: 'TEST ONLY M303 published node' },
      id: nodeId,
      revision: node.revision,
      updateMask: 'name',
    },
    headers: { Authorization: `Bearer ${session.access_token}` },
  });
  expect(changed.status()).toBe(200);
  const notified = await poll;
  expect(notified.status).toBe(200);
  expect(JSON.parse(notified.body.toString()).desired_version).toBe('1');
  await expect(page.getByTestId('publish-desired')).toHaveText('1');
  await expect(page.getByTestId('publish-status')).toHaveText('发布中');
  await expect(page.getByTestId('publish-offline')).toBeVisible();
  await download(identity, '1');
  expect(
    await machineStatus('/agent/v1/configs/1/result', identity, {
      status: 'APPLIED',
      version: '1',
    }),
  ).toBe(200);
  await expect(page.getByTestId('publish-status')).toHaveText('已生效');
  await expect(page.getByTestId('publish-applied')).toHaveText('1');
  await page.getByTestId('publish-retry').click();
  await expect(page.getByTestId('publish-desired')).toHaveText('2');
  await download(identity, '2');
  const failed = {
    error_code: 'OPENRESTY_TEST_FAILED',
    error_summary:
      'TEST ONLY controlled protocol failure; rendering remains M3-04',
    rollback_version: '1',
    status: 'FAILED',
    version: '2',
  };
  expect(
    await machineStatus('/agent/v1/configs/2/result', identity, failed),
  ).toBe(200);
  await expect(page.getByTestId('publish-status')).toHaveText('部分失败');
  await expect(page.getByTestId('publish-failure')).toContainText(
    'OPENRESTY_TEST_FAILED',
  );
  await expect(page.getByTestId('publish-applied')).toHaveText('1');
  await page.getByTestId('publish-retry').click();
  await expect(page.getByTestId('publish-desired')).toHaveText('3');
  await download(identity, '3');
  expect(
    await machineStatus('/agent/v1/configs/3/result', identity, {
      status: 'APPLIED',
      version: '3',
    }),
  ).toBe(200);
  expect(
    await machineStatus('/agent/v1/configs/2/result', identity, failed),
  ).toBe(200);
  await expect(page.getByTestId('publish-status')).toHaveText('已生效');
  await expect(page.getByTestId('publish-applied')).toHaveText('3');
});
test('M3-03 publication permissions preserve management and customer isolation', async ({
  page,
}) => {
  const viewer = await login(page, 'admin', 'm203-viewer');
  await page.goto('/admin/#/cdn/nodes');
  await page
    .locator(`[data-testid="node-publication-${nodeId}"]:visible`)
    .click();
  await expect(page.getByTestId('publish-status')).toBeVisible();
  await expect(page.getByTestId('publish-retry')).toHaveCount(0);
  expect(
    await responseStatus(
      page.request.post(`/api/admin/v1/nodes/${nodeId}/publication/retry`, {
        data: { nodeId },
        headers: { Authorization: `Bearer ${viewer.access_token}` },
      }),
    ),
  ).toBe(403);
  for (const username of ['m203-finance']) {
    await page.context().clearCookies();
    await page.evaluate(() => {
      localStorage.clear();
      sessionStorage.clear();
    });
    const result = await login(page, 'admin', username);
    expect(
      await responseStatus(
        page.request.get(`/api/admin/v1/nodes/${nodeId}/publication`, {
          headers: { Authorization: `Bearer ${result.access_token}` },
        }),
      ),
    ).toBe(403);
  }
  await page.context().clearCookies();
  await page.evaluate(() => {
    localStorage.clear();
    sessionStorage.clear();
  });
  const customer = await login(page, 'user', 'm201-customer');
  expect(
    await responseStatus(
      page.request.get(`/api/admin/v1/nodes/${nodeId}/publication`, {
        headers: { Authorization: `Bearer ${customer.access_token}` },
      }),
    ),
  ).toBe(401);
});
