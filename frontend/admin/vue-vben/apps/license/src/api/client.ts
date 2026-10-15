import { createApiClient } from '@cdn/api/license';

import { readPortalContent } from '#/transport/portal';
import { sellerTransport } from '#/transport/rest/client';

export const apiClient = Object.assign(createApiClient(sellerTransport), {
  portal: { read: readPortalContent },
});
