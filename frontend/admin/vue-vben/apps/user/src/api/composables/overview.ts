import { computed } from 'vue';

import { dateUtil } from '@vben/utils';

import { useQuery } from '@tanstack/vue-query';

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
