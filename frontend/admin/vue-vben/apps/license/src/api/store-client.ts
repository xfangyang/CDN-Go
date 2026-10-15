import { createApiClient } from '@cdn/api/license/store';

import { storeTransport } from '#/transport/rest/store-client';

export const storeClient = createApiClient(storeTransport());
export function storeWriteClient(key: string) {
  return createApiClient(storeTransport(key));
}
