import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';

export function useAccountSecurity() {
  return useQuery({
    queryKey: ['user', 'mfa'],
    queryFn: () => userApi.userAccountService.MfaStatus({}),
    retry: false,
  });
}
