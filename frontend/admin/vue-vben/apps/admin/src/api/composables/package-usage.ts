import type { Ref } from 'vue';
import { computed, ref, shallowRef } from 'vue';

import { useUserStore } from '@vben/stores';

import { useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';

const service = cdnApiClient.packageUsageService;

type HistoryRequest = Parameters<typeof service.GetHistory>[0];
export type AdminPackageUsageRange = Omit<HistoryRequest, 'before'>;

export function useAdminPackageMonitor(id: Ref<string | undefined>) {
  const user = useUserStore();
  return useQuery({
    enabled: computed(() => !!id.value),
    queryFn: () => service.GetMonitor({ id: id.value }),
    queryKey: computed(() => [
      'adminPackageMonitor',
      user.userInfo?.id,
      id.value,
    ]),
    refetchInterval: 15_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useAdminPackageUsageHistory() {
  const user = useUserStore();
  const request = shallowRef<HistoryRequest>();
  const previousCursors = ref<(string | undefined)[]>([]);
  const query = useQuery({
    enabled: computed(() => !!request.value),
    queryFn: () => {
      if (!request.value) throw new Error('PACKAGE_USAGE_RANGE_REQUIRED');
      return service.GetHistory(request.value);
    },
    queryKey: computed(() => [
      'adminPackageUsageHistory',
      user.userInfo?.id,
      request.value,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
  const nextBefore = computed(() => {
    const cursor = query.data.value?.nextBefore;
    return !query.isError.value && cursor !== request.value?.before
      ? cursor
      : undefined;
  });

  function clear() {
    previousCursors.value = [];
    request.value = undefined;
  }

  function search(range: AdminPackageUsageRange) {
    previousCursors.value = [];
    const current = request.value;
    if (
      current?.id === range.id &&
      current?.startAt === range.startAt &&
      current?.endAt === range.endAt &&
      current?.before === undefined
    ) {
      void query.refetch();
    } else {
      request.value = { ...range, before: undefined };
    }
  }

  function next() {
    if (!request.value || !nextBefore.value || query.isFetching.value) return;
    previousCursors.value.push(request.value.before);
    request.value = { ...request.value, before: nextBefore.value };
  }

  function previous() {
    if (
      !request.value ||
      previousCursors.value.length === 0 ||
      query.isFetching.value
    )
      return;
    request.value = { ...request.value, before: previousCursors.value.pop() };
  }

  return {
    canNext: computed(() => !!nextBefore.value),
    canPrevious: computed(() => previousCursors.value.length > 0),
    clear,
    next,
    page: computed(() => previousCursors.value.length + 1),
    previous,
    query,
    request,
    search,
  };
}

export function useAdminPackageUsageTimeZone(id: Ref<string | undefined>) {
  return useQuery({
    enabled: computed(() => !!id.value),
    queryFn: async () => {
      const result = await service.GetTimeZone({});
      if (!result.timeZone || result.timeZone === 'Local') {
        throw new Error('INVALID_PACKAGE_USAGE_TIME_ZONE');
      }
      new Intl.DateTimeFormat('en', {
        timeZone: result.timeZone,
      }).resolvedOptions();
      return result.timeZone;
    },
    queryKey: ['adminPackageUsageTimeZone'],
    refetchOnWindowFocus: false,
    retry: false,
  });
}
