import type { OverviewDimension, OverviewRange } from '@cdn/api/overview';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { dateUtil } from '@vben/utils';

import { useQuery, useQueryClient } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { userQueryClient } from '#/plugins/vue-query';
import { userMenus } from '#/router/catalog';
import { useUserAuth } from '#/stores/auth';

export async function fetchUserNavigation() {
  const auth = useUserAuth();
  const version = auth.sessionVersion;
  const navigation = await userQueryClient.fetchQuery({
    queryKey: ['userNavigation', version],
    queryFn: () => userApi.userPortalService.GetNavigation({}),
    staleTime: 0,
    retry: false,
  });
  if (version !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
  if (
    navigation.portal !== 'user' ||
    !navigation.account?.id ||
    navigation.account.userType !== 'CUSTOMER'
  )
    throw new Error('INVALID_USER_NAVIGATION');
  auth.profile = navigation.account;
  auth.menuKeys = userMenus(navigation.items || [], navigation.portal).map(
    (item) => item.key,
  );
  auth.navigationReady = true;
  auth.navigationError = false;
  return navigation;
}
export function useUserOverview() {
  const auth = useUserAuth();
  return useQuery({
    queryKey: computed(() => ['userOverview', auth.sessionVersion]),
    queryFn: () => userApi.userPortalService.GetOverview({}),
    enabled: computed(() => !!auth.token),
    retry: false,
    refetchOnWindowFocus: false,
  });
}

export function useUserDates() {
  const overview = useUserOverview();
  const zone = computed(() => {
    if (!overview.data.value) return undefined;
    const value = overview.data.value.timeZone || 'Asia/Shanghai';
    try {
      return new Intl.DateTimeFormat('en', {
        timeZone: value,
      }).resolvedOptions().timeZone;
    } catch (error) {
      console.error(error);
      return undefined;
    }
  });
  return {
    error: computed(
      () => overview.isError.value || (!!overview.data.value && !zone.value),
    ),
    format(value?: string) {
      if (!value || !zone.value) return '—';
      const instant = dateUtil.utc(value);
      return instant.isValid()
        ? instant.tz(zone.value).format('YYYY-MM-DD HH:mm:ss')
        : '—';
    },
    refetch: overview.refetch,
  };
}

// ---- M8-06 服务概览：只含本人数据 ----
export * from '@cdn/api/overview';

export function useUserNetwork(
  range: Ref<OverviewRange>,
  custom: Ref<{ from: string; to: string } | undefined>,
) {
  const auth = useUserAuth();
  return useQuery({
    queryKey: computed(() => [
      'userNetwork',
      auth.sessionVersion,
      range.value,
      range.value === 'CUSTOM' ? custom.value : undefined,
    ]),
    enabled: computed(
      () => !!auth.token && (range.value !== 'CUSTOM' || !!custom.value),
    ),
    queryFn: () =>
      userApi.userPortalService.GetNetwork({
        from: range.value === 'CUSTOM' ? custom.value?.from : undefined,
        range: range.value,
        to: range.value === 'CUSTOM' ? custom.value?.to : undefined,
      }),
    refetchInterval: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useUserTop(dimension: Ref<OverviewDimension>) {
  const auth = useUserAuth();
  return useQuery({
    queryKey: computed(() => ['userTop', auth.sessionVersion, dimension.value]),
    enabled: computed(() => !!auth.token),
    queryFn: () =>
      userApi.userPortalService.GetTop({ dimension: dimension.value }),
    refetchInterval: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useUserSummary() {
  const auth = useUserAuth();
  return useQuery({
    queryKey: computed(() => ['userSummary', auth.sessionVersion]),
    enabled: computed(() => !!auth.token),
    queryFn: () => userApi.userPortalService.GetSummary({}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** “刷新”按钮：除已单独重取的两项外，页面上的余额、套餐、图表和排行一起重读。 */
export function useRefreshUserFigures() {
  const client = useQueryClient();
  const refetched = new Set(['userOverview', 'userSummary']);
  return () =>
    client.invalidateQueries({
      predicate: (query) => !refetched.has(String(query.queryKey[0])),
    });
}
