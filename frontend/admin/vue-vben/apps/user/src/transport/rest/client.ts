import type { ClientTransport } from '@cdn/api/user';

import { createTokenSync, withTabLock } from '@vben/utils';

import { useUserAuth } from '#/stores/auth';

let refreshPending: null | Promise<string> = null;
let captchaHeaders: Record<string, string> = {};

export function setCaptchaHeaders(id: string, value: string) {
  captchaHeaders = { 'X-Captcha-Id': id, 'X-Captcha-Value': value };
}

// 只有本页已登录时才接收其他标签页续期得到的令牌。
const tokenSync = createTokenSync<string>('cdn-token:user', (token) => {
  const store = useUserAuth();
  if (store.token) store.token = token;
});

export async function refreshUserToken(): Promise<string> {
  if (refreshPending) return refreshPending;
  const store = useUserAuth();
  const version = store.sessionVersion;
  refreshPending = (async () => {
    // 刷新令牌用一次就作废，多个标签页轮流续期。
    const { data, response } = await withTabLock(
      'cdn-refresh:user',
      async () => {
        const response = await fetch('/api/user/v1/refresh-token', {
          method: 'POST',
          credentials: 'include',
          cache: 'no-store',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ grant_type: 'refresh_token' }),
        });
        const data = await response.json();
        // 锁释放前把新令牌发给其他标签页：它们手上的旧令牌已经作废。
        if (response.ok && data.access_token)
          tokenSync.publish(data.access_token);
        return { data, response };
      },
    );
    if (!response.ok || !data.access_token) {
      if (store.sessionVersion === version) store.clear();
      throw new Error('SESSION_EXPIRED');
    }
    if (store.sessionVersion !== version) throw new Error('SESSION_CHANGED');
    store.token = data.access_token;
    return store.token;
  })().finally(() => {
    refreshPending = null;
  });
  return refreshPending;
}

export class UserApiError extends Error {
  constructor(
    public readonly status: number,
    message = '',
    public readonly reason = '',
    public readonly metadata: Record<string, string> = {},
  ) {
    super(message || reason || `HTTP_${status}`);
    this.name = 'UserApiError';
  }
}

export function createUserTransport(
  headers: Readonly<Record<string, string>> = {},
): ClientTransport {
  const requestHeaders = { ...headers };
  return {
    async unary(path, method, body) {
      const store = useUserAuth();
      const version = store.sessionVersion;
      const onceHeaders = captchaHeaders;
      captchaHeaders = {};
      let sentToken = '';
      const request = () => {
        sentToken = store.token;
        return fetch(path, {
          method,
          body,
          credentials: 'include',
          cache: 'no-store',
          headers: {
            'Content-Type': 'application/json',
            ...requestHeaders,
            ...onceHeaders,
            ...(store.token ? { Authorization: `Bearer ${store.token}` } : {}),
          },
        });
      };
      let response = await request();
      const expired = () =>
        response.status === 401 &&
        store.sessionVersion === version &&
        !/\/(?:login|refresh-token|captcha|initial-password|mfa\/verify)(?:\?|$)/.test(
          path,
        );
      // 请求发出后令牌已被换过（本页或另一个标签页续期）：直接用新令牌重发。
      if (expired() && store.token && store.token !== sentToken) {
        response = await request();
      }
      if (expired()) {
        await refreshUserToken();
        if (store.sessionVersion !== version)
          throw new Error('SESSION_CHANGED');
        response = await request();
      }
      const data = await response.json();
      if (store.sessionVersion !== version) throw new Error('SESSION_CHANGED');
      if (!response.ok) {
        if (
          response.status === 401 &&
          store.sessionVersion === version &&
          !path.includes('/mfa/verify')
        )
          store.clear();
        throw new UserApiError(
          response.status,
          data?.message,
          data?.reason,
          data?.metadata ?? {},
        );
      }
      return data;
    },
    serverStream() {
      throw new Error('Streaming is unavailable');
    },
    duplexStream() {
      throw new Error('Streaming is unavailable');
    },
  };
}

export const userTransport = createUserTransport();
