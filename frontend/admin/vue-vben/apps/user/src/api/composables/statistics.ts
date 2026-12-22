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

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';

import { useUserSummary } from './overview';

// ---- M8 统计分析：只含本人数据 ----
export * from '@cdn/api/statistics';

/** Whether rankings show and filter by the owning account. */
export const statisticsByUser = false;

const service = () => userApi.userPortalService;
const options = { refetchOnWindowFocus: false, retry: false } as const;

export function useTrafficSeries(filter: Ref<SeriesFilter>) {
  const auth = useUserAuth();
  return useQuery({
    ...options,
    queryKey: computed(() => [
      'statTraffic',
      auth.sessionVersion,
      filter.value,
    ]),
    enabled: computed(
      () => !!auth.token && rangeReady(filter.value.range, filter.value.custom),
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
  const auth = useUserAuth();
  return useQuery({
    ...options,
    queryKey: computed(() => ['statPorts', auth.sessionVersion, filter.value]),
    enabled: computed(
      () => !!auth.token && rangeReady(filter.value.range, filter.value.custom),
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
  const auth = useUserAuth();
  return useQuery({
    ...options,
    queryKey: computed(() => [
      'statSiteRanking',
      auth.sessionVersion,
      dimension.value,
      filter.value,
    ]),
    enabled: computed(
      () => !!auth.token && rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      service().GetSiteRanking({
        ...rangeQuery(filter.value.range, filter.value.custom),
        dimension: dimension.value,
        keyword: filter.value.keyword || undefined,
        // 服务端只按登录账号过滤，从不接受用户编号。R-ES-01
        userId: undefined,
      }),
    // “10 分钟实时”每 10 秒重读一次。
    refetchInterval: () => (filter.value.range === 'M10' ? 10_000 : 60_000),
  });
}

export function usePortRanking(
  dimension: Ref<PortDimension>,
  filter: Ref<RankingFilter>,
) {
  const auth = useUserAuth();
  return useQuery({
    ...options,
    queryKey: computed(() => [
      'statPortRanking',
      auth.sessionVersion,
      dimension.value,
      filter.value,
    ]),
    enabled: computed(
      () => !!auth.token && rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      service().GetPortRanking({
        ...rangeQuery(filter.value.range, filter.value.custom),
        dimension: dimension.value,
        keyword: filter.value.keyword || undefined,
        port: filter.value.port,
        userId: undefined,
      }),
    refetchInterval: () => (filter.value.range === 'M10' ? 10_000 : 60_000),
  });
}

/** The site's time zone, which chart axes and the data time are shown in. */
export function useStatisticsZone() {
  const summary = useUserSummary();
  return computed(() => summary.data.value?.timeZone || 'Asia/Shanghai');
}
