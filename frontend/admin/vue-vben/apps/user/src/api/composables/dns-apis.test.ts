import { describe, expect, it, vi } from 'vitest';

vi.mock('#/api/client', () => ({ userApi: {} }));
vi.mock('#/stores/auth', () => ({ useUserAuth: () => ({}) }));

const { userDNSCredentialKeys, userDNSCredentialsJson } =
  await import('./dns-apis');

// M6-06 / decision 0008: the user portal builds the same credentials JSON the
// server parses for operator DNS accounts.
describe('user DNS API credentials', () => {
  it('lists provider keys, with two dnspod modes', () => {
    expect(userDNSCredentialKeys('cloudflare')).toEqual(['api_token']);
    expect(userDNSCredentialKeys('dnspod', 'token')).toEqual([
      'login_token',
      'contact_email',
    ]);
    // M7-12: second-batch providers.
    expect(userDNSCredentialKeys('dnsla')).toEqual(['api_id', 'api_secret']);
    expect(userDNSCredentialKeys('dns51')).toEqual(['api_key', 'api_secret']);
    expect(userDNSCredentialKeys('dnscom')).toEqual(['api_key', 'api_secret']);
    expect(userDNSCredentialKeys('jdcloud')).toEqual([
      'access_key_id',
      'access_key_secret',
    ]);
    expect(userDNSCredentialKeys('unknown')).toEqual([]);
  });

  it('trims values, drops empty optional keys and keeps the email apart', () => {
    expect(
      JSON.parse(
        userDNSCredentialsJson('aliyun', 'api', {
          access_key_id: ' FAKE_ID ',
          access_key_secret: 'FAKE_SECRET',
          security_token: '',
        }),
      ),
    ).toEqual({
      credentials: {
        access_key_id: 'FAKE_ID',
        access_key_secret: 'FAKE_SECRET',
      },
    });
    expect(
      JSON.parse(
        userDNSCredentialsJson('dnspod_intl', 'api', {
          contact_email: 'dns@example.test',
          login_token: 'FAKE_TOKEN',
        }),
      ),
    ).toEqual({
      contact_email: 'dns@example.test',
      credentials: { login_token: 'FAKE_TOKEN' },
    });
  });

  it('rejects missing required values and unknown providers', () => {
    expect(() => userDNSCredentialsJson('cloudflare', 'api', {})).toThrow(
      'DNS_CREDENTIALS_REQUIRED',
    );
    expect(() => userDNSCredentialsJson('x', 'api', {})).toThrow(
      'DNS_INVALID_PROVIDER',
    );
  });
});
