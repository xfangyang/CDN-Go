import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';

export function useLicenseMode() {
  const auth = useUserAuth();
  return useQuery({
    queryKey: ['user', 'license-mode'],
    queryFn: () => userApi.licenseModeService.Mode({}),
    enabled: computed(() => Boolean(auth.token)),
    refetchInterval: 30_000,
    retry: false,
  });
}
