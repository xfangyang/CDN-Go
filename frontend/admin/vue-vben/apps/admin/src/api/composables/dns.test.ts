import { createApp, effectScope } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { describe, expect, it, vi } from 'vitest';

import {
  dnsCredentialKeys,
  dnsCredentialsInput,
  dnsStateName,
  useCreateDNSAccount,
  useUpdateDNSAccount,
} from './dns';

const methods = vi.hoisted(() => ({ Create: vi.fn(), Update: vi.fn() }));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: { dNSAccountService: methods },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));

describe('m4-02 R-DNS-01/05/06 write-only credentials and generation', () => {
  it('uses only the selected complete auth shape, discarding stale keys on auth mode switch', () => {
    const fields = {
      access_key_id: 'FAKE_ID',
      access_key_secret: 'FAKE_SECRET',
      secret_id: 'FAKE_SID',
      secret_key: 'FAKE_SKEY',
      login_token: 'FAKE_TOKEN',
      api_token: 'FAKE_API',
      api_id: 'FAKE_API_ID',
      api_key: 'FAKE_API_KEY',
      api_secret: 'FAKE_API_SECRET',
      contact_email: 'fake@example.invalid',
    };
    for (const [provider, mode] of [
      ['aliyun', 'tc'],
      ['dnspod', 'tc'],
      ['dnspod', 'token'],
      ['dnspod_intl', 'token'],
      ['cloudflare', 'tc'],
      ['dnsla', 'tc'],
      ['dns51', 'tc'],
      ['dnscom', 'tc'],
      ['jdcloud', 'tc'],
    ] as const) {
      const body = JSON.parse(dnsCredentialsInput(provider, mode, fields));
      expect(Object.keys(body.credentials).sort()).toEqual(
        dnsCredentialKeys(provider, mode)
          .filter(
            (k) =>
              k !== 'contact_email' &&
              k !== 'security_token' &&
              k !== 'session_token',
          )
          .sort(),
      );
    }
    expect(() => dnsCredentialsInput('cloudflare', 'tc', {})).toThrow(
      'DNS_CREDENTIALS_REQUIRED',
    );
    expect(() => dnsCredentialsInput('unknown', 'tc', fields)).toThrow(
      'DNS_INVALID_PROVIDER',
    );
    expect(dnsCredentialsInput('cloudflare', 'tc', fields)).not.toContain(
      'FAKE_SECRET',
    );
  });
  it('compares bigint generation strings without numeric precision loss', () => {
    expect(
      dnsStateName({
        desiredGeneration: '9007199254740993',
        readbackGeneration: '9007199254740992',
      } as never),
    ).toBe('pending');
    expect(
      dnsStateName({
        desiredGeneration: '9007199254740993',
        readbackGeneration: '9007199254740993',
      } as never),
    ).toBe('verified');
    expect(
      dnsStateName({ desiredGeneration: '2', intentGeneration: '1' } as never),
    ).toBe('uncertain');
    expect(
      dnsStateName({
        desiredGeneration: '0',
        readbackGeneration: '0',
      } as never),
    ).toBe('pending');
  });
  it('resets credential-bearing mutation variables, strips responses and hides transport errors', async () => {
    const client = new QueryClient();
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const mutations = app.runWithContext(() =>
      scope.run(() => ({
        create: useCreateDNSAccount(),
        update: useUpdateDNSAccount(),
      })),
    );
    if (!mutations) throw new Error('fixture scope unavailable');
    try {
      methods.Create.mockResolvedValue({
        id: '9007199254740993',
        credentialsJson: 'FAKE_M402_SECRET',
      });
      const result = await mutations.create.mutateAsync({
        credentialsJson: 'FAKE_M402_SECRET',
      });
      expect(result.credentialsJson).toBeUndefined();
      methods.Update.mockRejectedValue({
        message: 'transport',
        config: { data: 'FAKE_M402_SECRET' },
        response: { data: 'FAKE_M402_SECRET' },
      });
      await expect(
        mutations.update.mutateAsync({
          id: '9007199254740993',
          revision: '5',
          values: { credentialsJson: 'FAKE_M402_NEW_SECRET' },
        }),
      ).rejects.toThrow();
      expect(JSON.stringify(mutations.update.error.value)).not.toContain(
        'FAKE_M402',
      );
      mutations.create.reset();
      mutations.update.reset();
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
