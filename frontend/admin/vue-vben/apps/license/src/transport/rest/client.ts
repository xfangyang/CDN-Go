import type { ClientTransport } from '@cdn/api/license';

import { useSellerAuth } from '#/stores/seller-auth';

export const sellerTransport: ClientTransport = {
  async unary(path, method, body) {
    const store = useSellerAuth();
    const token = store.token;
    const response = await fetch(path, {
      method,
      headers: {
        'Content-Type': 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body,
      cache: 'no-store',
      credentials: 'omit',
    });
    const data = await response.json();
    if (!response.ok) {
      if (
        response.status === 401 &&
        store.token === token &&
        !path.includes('/auth/login') &&
        !path.includes('/auth/verify')
      )
        store.clear();
      throw new Error(data.reason || `HTTP_${response.status}`);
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
