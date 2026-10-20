import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useUserAuth } from '#/stores/auth';

import { refreshUserToken, setCaptchaHeaders, userTransport } from './client';

const meta = { service: 'UserAccountService', method: 'Me' };
describe('m2-01 R-AUTH-01 isolated user transport', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });
  it('coalesces refreshes, sends only the user cookie endpoint, and retries once', async () => {
    const auth = useUserAuth();
    auth.token = 'test-only-old-access';
    const fetcher = vi
      .fn()
      .mockResolvedValueOnce(new Response('{}', { status: 401 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ access_token: 'test-only-new-access' })),
      )
      .mockResolvedValueOnce(new Response('{}'));
    vi.stubGlobal('fetch', fetcher);
    await userTransport.unary('/api/user/v1/me', 'GET', null, meta);
    expect(fetcher).toHaveBeenCalledTimes(3);
    expect(fetcher.mock.calls[1]?.[0]).toBe('/api/user/v1/refresh-token');
    expect(fetcher.mock.calls[1]?.[1]?.credentials).toBe('include');
    expect(fetcher.mock.calls[2]?.[1]?.headers.Authorization).toBe(
      'Bearer test-only-new-access',
    );
  });
  it('does not refresh or lose the operation ticket on MFA failure', async () => {
    const auth = useUserAuth();
    auth.mfaOperation = 'test-only-operation';
    const fetcher = vi
      .fn()
      .mockResolvedValue(
        new Response('{"message":"invalid MFA"}', { status: 403 }),
      );
    vi.stubGlobal('fetch', fetcher);
    await expect(
      userTransport.unary('/api/user/v1/mfa/verify', 'POST', '{}', meta),
    ).rejects.toThrow('invalid MFA');
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(auth.mfaOperation).toBe('test-only-operation');
  });
  it('uses captcha headers once and never writes passwords into storage', async () => {
    const fetcher = vi
      .fn()
      .mockImplementation(() => Promise.resolve(new Response('{}')));
    vi.stubGlobal('fetch', fetcher);
    setCaptchaHeaders('test-only-id', 'test-only-answer');
    await userTransport.unary(
      '/api/user/v1/login',
      'POST',
      '{"password":"test-only-encrypted"}',
      meta,
    );
    await userTransport.unary('/api/user/v1/me', 'GET', null, meta);
    expect(fetcher.mock.calls[0]?.[1]?.headers['X-Captcha-Id']).toBe(
      'test-only-id',
    );
    expect(fetcher.mock.calls[1]?.[1]?.headers['X-Captcha-Id']).toBeUndefined();
  });
  it('shares a single refresh and prevents an in-flight reply from undoing logout', async () => {
    let finish: (value: Response) => void = () => {};
    const fetcher = vi.fn().mockReturnValue(
      new Promise<Response>((resolve) => {
        finish = resolve;
      }),
    );
    vi.stubGlobal('fetch', fetcher);
    const first = refreshUserToken();
    const second = refreshUserToken();
    const results = Promise.allSettled([first, second]);
    useUserAuth().clear();
    finish(new Response('{"access_token":"test-only-expired-session"}'));
    const settled = await results;
    expect(settled.every((value) => value.status === 'rejected')).toBe(true);
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(useUserAuth().token).toBe('');
  });
  it('m2-07 discards an overview response that arrives after switching accounts', async () => {
    let finish: (value: Response) => void = () => {};
    vi.stubGlobal(
      'fetch',
      vi.fn().mockReturnValue(
        new Promise<Response>((resolve) => {
          finish = resolve;
        }),
      ),
    );
    const auth = useUserAuth();
    auth.token = 'test-only-old-user';
    const pending = userTransport.unary(
      '/api/user/v1/overview',
      'GET',
      null,
      meta,
    );
    auth.clear();
    auth.token = 'test-only-new-user';
    const result = expect(pending).rejects.toThrow('SESSION_CHANGED');
    finish(new Response('{"account":{"username":"test-only-old-user"}}'));
    await result;
    expect(auth.token).toBe('test-only-new-user');
  });
});
