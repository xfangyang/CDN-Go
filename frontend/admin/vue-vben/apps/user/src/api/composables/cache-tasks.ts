// M6-08: the customer's purge and preload records and daily quota.
import type {
  cdnservicev1_CacheQuotaItem as MyCacheQuotaItem,
  cdnservicev1_CacheTask as MyCacheTask,
  cdnservicev1_CacheTaskType as MyCacheTaskType,
} from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';
import {
  PaginationQuery,
  toPaginationTotal,
} from '#/transport/rest/pagination';

export type { MyCacheQuotaItem, MyCacheTask, MyCacheTaskType };

export function useMyCacheTasks(page: Ref<number>, pageSize: number) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await userApi.myCacheTaskService.List(
        new PaginationQuery({
          orderBy: ['-id'],
          paging: { page: page.value, pageSize },
        }).toRawParams(),
      );
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'myCacheTasks',
      auth.sessionVersion,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useMyCacheQuota() {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await userApi.myCacheTaskService.Quota({});
      return result.items ?? [];
    },
    queryKey: computed(() => ['myCacheQuota', auth.sessionVersion]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export const myCacheTaskApi = {
  create: (type: MyCacheTaskType, targets: string) =>
    userApi.myCacheTaskService.Create({ targets, type, userId: undefined }),
};
