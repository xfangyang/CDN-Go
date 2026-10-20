import { computed } from 'vue';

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
