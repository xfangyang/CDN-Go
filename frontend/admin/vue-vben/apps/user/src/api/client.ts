import { createApiClient } from '@cdn/api/user';

import { userTransport } from '#/transport/rest/client';

export const userApi = createApiClient(userTransport);
