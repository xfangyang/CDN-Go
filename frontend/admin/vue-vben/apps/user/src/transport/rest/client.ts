import type { ClientTransport } from '@cdn/api/user';

import { useUserAuth } from '#/stores/auth';

let refreshPending: null | Promise<string> = null;
let captchaHeaders: Record<string, string> = {};

export function setCaptchaHeaders(id: string, value: string) {
  captchaHeaders = { 'X-Captcha-Id': id, 'X-Captcha-Value': value };
}

export async function refreshUserToken(): Promise<string> {
  if (refreshPending) return refreshPending;
  const store = useUserAuth();
  const version = store.sessionVersion;
  refreshPending = (async () => {
    const response = await fetch('/api/user/v1/refresh-token', {
      method: 'POST',
      credentials: 'include',
      cache: 'no-store',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ grant_type: 'refresh_token' }),
    });
    const data = await response.json();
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

export const userTransport: ClientTransport = {
  async unary(path, method, body) {
    const store = useUserAuth();
    const version = store.sessionVersion;
    const onceHeaders = captchaHeaders;
    captchaHeaders = {};
    const request = () =>
      fetch(path, {
        method,
        body,
        credentials: 'include',
        cache: 'no-store',
        headers: {
          'Content-Type': 'application/json',
          ...onceHeaders,
          ...(store.token ? { Authorization: `Bearer ${store.token}` } : {}),
        },
      });
    let response = await request();
    if (
      response.status === 401 &&
      store.sessionVersion === version &&
      !/\/(?:login|refresh-token|captcha|initial-password|mfa\/verify)(?:\?|$)/.test(
        path,
      )
    ) {
      await refreshUserToken();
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
      throw new Error(data.message || data.reason || `HTTP_${response.status}`);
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
