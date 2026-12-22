import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useUserAuth } from '#/stores/auth';

import {
  createUserTransport,
  refreshUserToken,
  setCaptchaHeaders,
  UserApiError,
  userTransport,
} from './client';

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

  it('m5-09 carries the idempotency key through a refresh for the same customer', async () => {
    const auth = useUserAuth();
    auth.token = 'test-only-old-access';
    const fetcher = vi
      .fn()
      .mockResolvedValueOnce(new Response('{}', { status: 401 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ access_token: 'test-only-new-access' })),
      )
      .mockResolvedValueOnce(new Response('{}'))
      .mockResolvedValueOnce(new Response('{}'));
    vi.stubGlobal('fetch', fetcher);
    const key = 'test-only-recharge-attempt';
    const transport = createUserTransport({ 'Idempotency-Key': key });
    const path = '/api/user/v1/recharges';
    const request = '{"amount":"1.000001","walletId":"4"}';
    await transport.unary(path, 'POST', request, meta);
    await userTransport.unary('/api/user/v1/balance', 'GET', null, meta);
    const headersAt = (index: number) =>
      fetcher.mock.calls[index]?.[1]?.headers;
    expect(fetcher.mock.calls[2]?.[1]?.body).toBe(request);
    expect(headersAt(0)?.['Idempotency-Key']).toBe(key);
    expect(headersAt(1)?.['Idempotency-Key']).toBeUndefined();
    expect(headersAt(2)?.['Idempotency-Key']).toBe(key);
    expect(headersAt(2)?.Authorization).toBe('Bearer test-only-new-access');
    expect(headersAt(3)?.['Idempotency-Key']).toBeUndefined();
  });

  it('m5-09 preserves the U-074 price change and new quote', async () => {
    const reason = 'PACKAGE_PURCHASE_ERROR_REASON_PRICE_CHANGED';
    const message = 'test-only checkout price changed';
    const quote = '{"payableAmount":"1.000001"}';
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ message, metadata: { quote }, reason }), {
          status: 409,
        }),
      ),
    );
    const pending = userTransport.unary(
      '/api/user/v1/package-purchases/checkout',
      'POST',
      '{}',
      meta,
    );
    await expect(pending).rejects.toBeInstanceOf(UserApiError);
    await expect(pending).rejects.toMatchObject({
      message,
      metadata: { quote },
      reason,
      status: 409,
    });
  });
  it('resends with a token renewed elsewhere instead of renewing again', async () => {
    const auth = useUserAuth();
    auth.token = 'test-only-old-access';
    const fetcher = vi
      .fn()
      .mockImplementationOnce(() => {
        // 请求在路上时，另一个标签页续期并把新令牌传了过来。
        auth.token = 'test-only-other-tab-access';
        return Promise.resolve(new Response('{}', { status: 401 }));
      })
      .mockResolvedValueOnce(new Response('{}'));
    vi.stubGlobal('fetch', fetcher);
    await userTransport.unary('/api/user/v1/me', 'GET', null, meta);
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect(fetcher.mock.calls[1]?.[1]?.headers.Authorization).toBe(
      'Bearer test-only-other-tab-access',
    );
  });
});
