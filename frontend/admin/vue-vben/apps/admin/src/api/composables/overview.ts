import { computed } from 'vue';

import { useUserStore } from '@vben/stores';

import { useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';

export function useAdminOverview() {
  const user = useUserStore();
  return useQuery({
    queryKey: computed(() => ['adminPortalOverview', user.userInfo?.id]),
    queryFn: () => cdnApiClient.cdnAdminPortalService.GetOverview({}),
    retry: false,
    refetchOnWindowFocus: false,
  });
}
