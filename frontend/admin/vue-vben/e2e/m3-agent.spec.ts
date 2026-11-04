import { Buffer } from 'node:buffer';
import { createHash, createHmac, randomBytes, randomUUID } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import { request as httpsRequest } from 'node:https';
import { dirname, join } from 'node:path';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login } from './m2-helpers';

// Use a Node TLS client for machine secrets: Playwright never records their request/response bodies.
async function machineJSON(
  url: URL,
  ca: Buffer,
  body: string,
  headers: Record<string, string>,
): Promise<{ body: Record<string, unknown>; status: number }> {
  return new Promise((resolve, reject) => {
    const request = httpsRequest(
      url,
      {
        ca,
        headers: {
          ...headers,
          'Content-Length': Buffer.byteLength(body).toString(),
          'Content-Type': 'application/json',
        },
        method: 'POST',
        timeout: 10_000,
      },
      (response) => {
        const chunks: Buffer[] = [];
        response.on('data', (chunk: Buffer) => chunks.push(chunk));
        response.on('error', reject);
        response.on('end', () => {
          try {
            resolve({
              body: JSON.parse(Buffer.concat(chunks).toString()),
              status: response.statusCode || 0,
            });
          } catch {
            reject(new Error('Machine endpoint returned invalid JSON'));
          }
        });
      },
    );
    request.on('error', reject);
    request.on('timeout', () =>
      request.destroy(new Error('Machine request timed out')),
    );
    request.end(body);
  });
}

test('M3-02 real registration and heartbeats drive the management online/offline state', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const runtime = await readRuntime();
  const session = await login(page, 'admin', 'admin');
  const ca = await readFile(runtime.masterCAFile);
  const issued = await machineJSON(
    new URL('/api/admin/v1/install-tokens', 'https://localhost:7794'),
    ca,
    JSON.stringify({
      areaId: '9007199254741993',
      releaseVersion: '0.0.0-test-only-m301',
    }),
    { Authorization: `Bearer ${session.access_token}` },
  );
  expect(issued.status).toBe(200);
  const credential = randomBytes(32);
  const registration = {
    agent_version: '0.0.0-test-only-m302',
    arch: 'amd64',
    credential: credential.toString('base64'),
    hostname: 'TEST ONLY M302 browser node',
    install_token: issued.body.token,
    installation_id: randomUUID(),
    ips: ['10.0.0.20'],
    main_ip: '192.0.2.40',
    openresty_version: '1.27.1.2',
    os: 'linux',
    registration_request_id: randomUUID(),
    supported_schema_versions: [1],
  };
  const privateFile = join(
    dirname(runtime.binaryDirectory),
    'test-only-m302-agent.json',
  );
  // Retained only in the fixture's private 0700 directory, so the final passing dataset is reusable.
  await writeFile(privateFile, JSON.stringify(registration), { mode: 0o600 });
  const registered = await machineJSON(
    new URL('/agent/v1/register', runtime.masterCommunicationURL),
    ca,
    JSON.stringify(registration),
    {},
  );
  expect(registered.status).toBe(200);
  const nodeId = String(registered.body.node_id);
  expect(nodeId).toMatch(/^\d+$/);
  await writeFile(
    privateFile,
    JSON.stringify({
      credential: credential.toString('base64'),
      node_id: nodeId,
    }),
    { mode: 0o600 },
  );
  const heartbeat = async () => {
    const path = '/agent/v1/heartbeat';
    const timestamp = Math.floor(Date.now() / 1000).toString();
    const nonce = randomBytes(16).toString('hex');
    const body = JSON.stringify({
      agent_version: registration.agent_version,
      applied_version: '0',
      metrics: {
        cpu_percent: 10,
        memory_total_bytes: '100',
        memory_used_bytes: '50',
      },
      openresty_version: registration.openresty_version,
      supported_schema_versions: [1],
    });
    const signature = createHmac('sha256', credential)
      .update(
        [
          'POST',
          path,
          timestamp,
          nonce,
          createHash('sha256').update(body).digest('hex'),
        ].join('\n'),
      )
      .digest('hex');
    const response = await machineJSON(
      new URL(path, runtime.masterCommunicationURL),
      ca,
      body,
      {
        'X-Node-ID': nodeId,
        'X-Nonce': nonce,
        'X-Signature': signature,
        'X-Timestamp': timestamp,
      },
    );
    expect(response.status).toBe(200);
  };
  await heartbeat();
  await page.goto('/admin/#/cdn/nodes');
  const refresh = async () => {
    const response = page.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/admin/v1/nodes',
    );
    await page.reload();
    const loaded = await response;
    expect(loaded.status()).toBe(200);
  };
  await refresh();
  const online = page
    .locator(`.vxe-table--main-wrapper tr[rowid="${nodeId}"]`)
    .getByTestId(`node-online-${nodeId}`);
  await expect(online).toHaveText('是');
  // Observe the actual 60-second rule through HTTP and the rendered page, without altering DB timestamps.
  await new Promise((resolve) => setTimeout(resolve, 61_000));
  await refresh();
  await expect(online).toHaveText('否');
  await heartbeat();
  await refresh();
  await expect(online).toHaveText('是');
  credential.fill(0);
});
