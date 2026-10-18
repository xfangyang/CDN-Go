import { createApiClient } from '@cdn/api/user';

import { readPortalContent } from '#/transport/portal';
import { userTransport } from '#/transport/rest/client';

// 本地应用展示适配器，不是未定义的业务 API。 / A local presentation adapter, not an invented business API.
export const apiClient = { portal: { read: readPortalContent } };
export const userApi = createApiClient(userTransport);
