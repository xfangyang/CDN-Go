import { createApiClient } from '@cdn/api/license/store';

import { publicTransport } from '#/transport/rest/public-client';

export const publicClient = createApiClient(publicTransport);
