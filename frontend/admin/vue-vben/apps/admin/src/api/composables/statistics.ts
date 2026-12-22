import type {
  PortDimension,
  RankingFilter,
  SeriesFilter,
  SiteDimension,
} from '@cdn/api/statistics';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { rangeQuery, rangeReady } from '@cdn/api/statistics';
import { useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';

import { useOverviewSummary } from './overview';

// ---- M8 统计分析：管理端看全部用户，可按用户缩小 ----
export * from '@cdn/api/statistics';

/** Whether rankings show and filter by the owning account. */
export const statisticsByUser = true;

const service = () => cdnApiClient.cdnAdminPortalService;
const options = { refetchOnWindowFocus: false, retry: false } as const;

export function useTrafficSeries(filter: Ref<SeriesFilter>) {
  return useQuery({
    ...options,
    queryKey: computed(() => ['statTraffic', filter.value]),
    enabled: computed(() =>
      rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      service().GetTrafficSeries({
        ...rangeQuery(filter.value.range, filter.value.custom),
        host: filter.value.host || undefined,
        port: filter.value.port,
      }),
    refetchInterval: 60_000,
  });
}

export function usePortSeries(filter: Ref<SeriesFilter>) {
  return useQuery({
    ...options,
    queryKey: computed(() => ['statPorts', filter.value]),
    enabled: computed(() =>
      rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      service().GetPortSeries({
        ...rangeQuery(filter.value.range, filter.value.custom),
        port: filter.value.port,
      }),
    refetchInterval: 60_000,
  });
}

export function useSiteRanking(
  dimension: Ref<SiteDimension>,
  filter: Ref<RankingFilter>,
) {
  return useQuery({
    ...options,
    queryKey: computed(() => [
      'statSiteRanking',
      dimension.value,
      filter.value,
    ]),
    enabled: computed(() =>
      rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      service().GetSiteRanking({
        ...rangeQuery(filter.value.range, filter.value.custom),
        dimension: dimension.value,
        keyword: filter.value.keyword || undefined,
        userId: filter.value.userId || undefined,
      }),
    // “10 分钟实时”每 10 秒重读一次。
    refetchInterval: () => (filter.value.range === 'M10' ? 10_000 : 60_000),
  });
}

export function usePortRanking(
  dimension: Ref<PortDimension>,
  filter: Ref<RankingFilter>,
) {
  return useQuery({
    ...options,
    queryKey: computed(() => [
      'statPortRanking',
      dimension.value,
      filter.value,
    ]),
    enabled: computed(() =>
      rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      service().GetPortRanking({
        ...rangeQuery(filter.value.range, filter.value.custom),
        dimension: dimension.value,
        keyword: filter.value.keyword || undefined,
        port: filter.value.port,
        userId: filter.value.userId || undefined,
      }),
    refetchInterval: () => (filter.value.range === 'M10' ? 10_000 : 60_000),
  });
}

/** The site's time zone, which chart axes and the data time are shown in. */
export function useStatisticsZone() {
  const summary = useOverviewSummary();
  return computed(() => summary.data.value?.timeZone || 'Asia/Shanghai');
}
