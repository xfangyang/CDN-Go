import type { Page } from '@playwright/test';

import { lstat, readFile, realpath } from 'node:fs/promises';
import { basename, dirname, isAbsolute, join } from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';

import { test as base } from '@playwright/test';

import {
  browserDependencyPointer,
  type BrowserSuite,
} from './browser-dependency-policy';
import { readRuntime, type Runtime } from './helpers';
import { login } from './m2-helpers';

export interface BrowserRuntime extends Runtime {
  dnsDependencies?: string;
  masterTLSURL: string;
  monitorManifest?: string;
  nativeDNSFile?: string;
  ownerFile?: string;
  parentRunId?: string;
  repository?: string;
  suite?: BrowserSuite;
  usageDependencies?: string;
}

export async function readBrowserDependency(
  suite: BrowserSuite,
): Promise<BrowserRuntime> {
  const current = await readRuntime();
  const pointer = browserDependencyPointer(current, suite, {
    baseURL: process.env.E2E_BASE_URL,
    reuseServer: process.env.E2E_REUSE_SERVER,
  });
  if (pointer.kind === 'legacy') {
    // Explicit legacy review entry points retain their original defaults. The daily gate
    // never silently reads a historical dataset when current dependencies are missing.
    return {
      ...current,
      dnsDependencies: process.env.CDN_M402_UI_DEPENDENCIES,
      masterTLSURL: pointer.baseURL,
      monitorManifest: fileURLToPath(
        new URL('../.cache/review/M3-11-final/monitor.json', import.meta.url),
      ),
      nativeDNSFile: fileURLToPath(
        new URL(
          '../.cache/review/M4-02-final/native-dns.json',
          import.meta.url,
        ),
      ),
      repository: process.env.CDN_M402_REPOSITORY,
    };
  }
  const path = pointer.path;
  if (!isAbsolute(path) || !/^[a-f0-9]{24}$/.test(current.runId ?? '')) {
    throw new Error('Unsafe current browser dependency pointer');
  }
  const runtime = (await readRuntime(path)) as BrowserRuntime;
  const directory = dirname(path);
  if (
    !/^[a-f0-9]{24}$/.test(runtime.runId ?? '') ||
    runtime.parentRunId !== current.runId ||
    runtime.suite !== suite ||
    runtime.masterTLSURL !== runtime.apiURL ||
    basename(directory) !== `browser-${suite}-${runtime.runId}` ||
    runtime.ownerFile !== join(directory, 'fixture-owner.json')
  ) {
    throw new Error('Browser dependency runtime owner mismatch');
  }
  for (const file of [path, runtime.ownerFile]) {
    const info = await lstat(file);
    if (
      !info.isFile() ||
      (info.mode & 0o777) !== 0o600 ||
      (await realpath(file)) !== file
    ) {
      throw new Error('Unsafe browser dependency runtime file');
    }
  }
  const owner = JSON.parse(await readFile(runtime.ownerFile, 'utf8')) as {
    containers: string[];
    database: string;
    directory: string;
    parentRunId: string;
    runId: string;
    suite: BrowserSuite;
  };
  if (
    owner.runId !== runtime.runId ||
    owner.parentRunId !== current.runId ||
    owner.suite !== suite ||
    owner.directory !== directory ||
    owner.database !== `cdn_go_e2e_${suite.replaceAll('-', '_')}` ||
    !owner.containers.includes(runtime.postgresContainer) ||
    !owner.containers.includes(runtime.redisContainer) ||
    owner.containers.some(
      (name) => !name.startsWith(`cdn-go-e2e-${runtime.runId}-`),
    )
  ) {
    throw new Error('Browser dependency storage owner mismatch');
  }
  for (const file of [
    runtime.monitorManifest,
    runtime.nativeDNSFile,
    runtime.dnsDependencies,
    runtime.usageDependencies,
  ]) {
    if (file && dirname(file) !== directory)
      throw new Error('Browser evidence escaped its current namespace');
  }
  return runtime;
}

function suiteTest(suite: BrowserSuite) {
  return base.extend({
    baseURL: async ({ baseURL: projectURL }, use) => {
      if (
        projectURL &&
        !['[::1]', '127.0.0.1', 'localhost'].includes(
          new URL(projectURL).hostname,
        )
      ) {
        throw new Error(
          'Browser project requires an isolated loopback service',
        );
      }
      const runtime = await readBrowserDependency(suite);
      await use(runtime.masterTLSURL);
    },
  });
}

export const scopedMonitorTest = suiteTest('scoped-monitor');
export const dnsTest = suiteTest('dns');

export async function loginScopedMonitor(
  page: Page,
  portal: 'admin' | 'user',
  username: string,
  password?: string,
  status = 200,
) {
  return login(
    page,
    portal,
    username,
    password,
    status,
    await readBrowserDependency('scoped-monitor'),
  );
}

export async function loginDNS(
  page: Page,
  portal: 'admin' | 'user',
  username: string,
  password?: string,
  status = 200,
) {
  return login(
    page,
    portal,
    username,
    password,
    status,
    await readBrowserDependency('dns'),
  );
}
