import type { ClientTransport } from '@cdn/api/license/store';

import { useStoreAuth } from '#/stores/store-auth';

export function storeTransport(key?: string): ClientTransport {
  return {
    async unary(path, method, body) {
      const store = useStoreAuth();
      const token = store.token;
      const response = await fetch(path, {
        method,
        headers: {
          'Content-Type': 'application/json',
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
          ...(key ? { 'Idempotency-Key': key } : {}),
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
          !path.includes('/auth/login')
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
}
