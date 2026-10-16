import { createApiClient } from '@cdn/api/license';

import { sellerTransport } from '#/transport/rest/client';

export const apiClient = createApiClient(sellerTransport);
