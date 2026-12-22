import { describe, expect, it, vi } from 'vitest';

import { authenticateResponseInterceptor } from '../preset-interceptors';

function setup(current: string) {
  const client = {
    isRefreshing: false,
    refreshTokenQueue: [],
    request: vi.fn().mockResolvedValue('resent'),
  };
  const doRefreshToken = vi.fn().mockResolvedValue('test-only-new');
  const doReAuthenticate = vi.fn().mockResolvedValue(undefined);
  const interceptor = authenticateResponseInterceptor({
    client: client as any,
    doReAuthenticate,
    doRefreshToken,
    enableRefreshToken: true,
    formatToken: (token) => `Bearer ${token}`,
    getToken: () => current,
  });
  return { client, doReAuthenticate, doRefreshToken, interceptor };
}

const unauthorized = (sent: string, retried = false) => ({
  config: {
    __isRetryRequest: retried,
    headers: { Authorization: `Bearer ${sent}` },
    url: '/api/admin/v1/me',
  },
  response: { status: 401 },
});

describe('admin 401 handling across tabs', () => {
  it('resends with a newer token without renewing', async () => {
    const { client, doRefreshToken, interceptor } = setup('test-only-newer');
    await interceptor.rejected?.(unauthorized('test-only-old'));
    expect(doRefreshToken).not.toHaveBeenCalled();
    expect(client.request.mock.calls[0]?.[1].headers.Authorization).toBe(
      'Bearer test-only-newer',
    );
  });

  it('does not sign out a retry whose token was replaced meanwhile', async () => {
    const { doReAuthenticate, interceptor } = setup('test-only-newer');
    await interceptor.rejected?.(unauthorized('test-only-old', true));
    expect(doReAuthenticate).not.toHaveBeenCalled();
  });

  it('still renews when the rejected token is the current one', async () => {
    const { doRefreshToken, interceptor } = setup('test-only-old');
    await interceptor.rejected?.(unauthorized('test-only-old'));
    expect(doRefreshToken).toHaveBeenCalledOnce();
  });
});
