import { execFileSync } from 'node:child_process';

import { createApp, effectScope } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { describe, expect, it, vi } from 'vitest';

import { useIssueCdnInstallToken } from './node';
import {
  nodeInstallCommand,
  nodeInstallExpired,
  validNodeBootstrap,
} from './node-installation';

const methods = vi.hoisted(() => ({ Issue: vi.fn() }));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: { installTokenService: methods },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

const now = Date.parse('2026-10-24T04:00:00Z');
function fixture() {
  return {
    bootstrap: {
      caSha256: '1'.repeat(64),
      installerSha256: '2'.repeat(64),
      masterUrl: 'https://TEST-ONLY.invalid:18443',
      releasePublicKeySha256: '3'.repeat(64),
    },
    data: {
      areaId: '1',
      consumedAt: undefined,
      createdAt: '2026-10-24T04:00:00Z',
      expiresAt: '2026-10-25T04:00:00Z',
      files: [],
      id: '1',
      manifestSha256: '4'.repeat(64),
      releaseVersion: 'TEST_ONLY_RELEASE',
    },
    installationReady: true,
    reason: '',
    token: 'TEST_ONLY_ONE_TIME_INSTALL_TOKEN',
  };
}

describe('m3-10 U-038 installation command and secret lifetime', () => {
  it('checks independent trust before HTTPS download and silently reads secrets into the environment', () => {
    const value = fixture();
    const command = nodeInstallCommand(value, now);
    expect(command).not.toContain(value.token);
    expect(command).not.toContain('curl -k');
    expect(command).not.toContain('--insecure');
    expect(command).toContain('/root/cdn-bootstrap/communication-ca.pem');
    expect(command).toContain('pkey -pubin');
    expect(command.indexOf('cdn_public_sha=')).toBeLessThan(
      command.indexOf('curl --fail'),
    );
    expect(command.indexOf('cdn_script_sha=')).toBeLessThan(
      command.indexOf('Installation token:'),
    );
    expect(command).toContain('read -r -s');
    expect(command).toContain('export CDN_AGENT_INSTALL_TOKEN');
    expect(command).toContain('--main-ip "$CDN_NODE_MAIN_IP"');
    expect(command).not.toContain('--token');
    execFileSync('bash', ['-n', '-c', command]);
  });
  it('fails closed for old servers, incomplete trust, non-HTTPS, expired or missing tokens', () => {
    const value = fixture();
    expect(nodeInstallCommand(undefined, now)).toBe('');
    expect(
      nodeInstallCommand({ ...value, installationReady: false }, now),
    ).toBe('');
    expect(
      nodeInstallCommand(
        { ...value, reason: 'INSTALLATION_TRUST_INVALID' },
        now,
      ),
    ).toBe('');
    expect(nodeInstallCommand({ ...value, token: '' }, now)).toBe('');
    expect(nodeInstallCommand({ ...value, bootstrap: undefined }, now)).toBe(
      '',
    );
    expect(nodeInstallCommand(value, Date.parse(value.data.expiresAt))).toBe(
      '',
    );
    expect(
      nodeInstallExpired(
        { ...value, data: { ...value.data, expiresAt: undefined } },
        now,
      ),
    ).toBe(true);
    for (const url of [
      'http://TEST-ONLY.invalid',
      'https://user:TEST_ONLY@TEST-ONLY.invalid',
      'https://TEST-ONLY.invalid/path',
      'https://TEST-ONLY.invalid/?q=1',
      'https://TEST-ONLY.invalid/?',
      'https://TEST-ONLY.invalid/#fragment',
      "https://TEST-ONLY.invalid/';touch /TEST_ONLY_FORBIDDEN",
    ]) {
      expect(validNodeBootstrap({ ...value.bootstrap, masterUrl: url })).toBe(
        false,
      );
    }
    for (const field of [
      'caSha256',
      'installerSha256',
      'releasePublicKeySha256',
    ]) {
      expect(
        nodeInstallCommand(
          { ...value, bootstrap: { ...value.bootstrap, [field]: '' } },
          now,
        ),
      ).toBe('');
    }
  });
  it('removes the one-time response from the actual Vue Query mutation cache after reset', async () => {
    methods.Issue.mockResolvedValue(fixture());
    const client = new QueryClient();
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const mutation = app.runWithContext(() =>
      scope.run(useIssueCdnInstallToken),
    );
    if (!mutation) throw new Error('TEST ONLY mutation scope unavailable');
    try {
      await mutation.mutateAsync({
        areaId: '1',
        releaseVersion: 'TEST_ONLY_RELEASE',
      });
      mutation.reset();
      await vi.waitFor(() =>
        expect(client.getMutationCache().getAll()).toHaveLength(0),
      );
      expect(client.getQueryCache().getAll()).toHaveLength(0);
    } finally {
      scope.stop();
      client.clear();
    }
  });
});
