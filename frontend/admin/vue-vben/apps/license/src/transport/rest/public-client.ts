import type { ClientTransport } from '@cdn/api/license/store';

// M1-08 / §14.1: public content never borrows either authenticated session.
export const publicTransport: ClientTransport = {
  async unary(path, method, body) {
    const response = await fetch(path, {
      method,
      body,
      cache: 'no-store',
      credentials: 'omit',
      headers: { 'Content-Type': 'application/json' },
    });
    const data = await response.json();
    if (!response.ok) throw new Error(data.reason || `HTTP_${response.status}`);
    return data;
  },
  serverStream() {
    throw new Error('Streaming is unavailable');
  },
  duplexStream() {
    throw new Error('Streaming is unavailable');
  },
};
