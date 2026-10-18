import { createApiClient } from '@cdn/api/cdn/admin';

import { transport } from './client';

export const cdnApiClient = createApiClient(transport);
