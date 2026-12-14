// M6-08: administrator purge/preload records and submissions.
import type {
  cdnservicev1_CacheTask as CdnCacheTask,
  cdnservicev1_CacheTaskType as CdnCacheTaskType,
} from '@cdn/api/cdn/admin';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery } from '#/transport/rest';

export type { CdnCacheTask, CdnCacheTaskType };

export function fetchCdnCacheTasks(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnCacheTasks', query],
    queryFn: () => cdnApiClient.cacheTaskService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function createCdnCacheTask(
  userId: string,
  type: CdnCacheTaskType,
  targets: string,
) {
  return cdnApiClient.cacheTaskService.Create({ targets, type, userId });
}
