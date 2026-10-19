import type { PaginationQuery } from '#/transport/rest/pagination';

import { userApi } from '#/api/client';

export function fetchAccountLogs(query: PaginationQuery, login: boolean) {
  const request = query.toRawParams();
  return login
    ? userApi.accountLogService.ListLogins(request)
    : userApi.accountLogService.ListOperations(request);
}

export { type cdnservicev1_AccountLog as AccountLog } from '@cdn/api/user';
