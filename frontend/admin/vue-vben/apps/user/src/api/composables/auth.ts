import { useMutation } from '@tanstack/vue-query';

import { userApi } from '#/api/client';

export function useUserLogin() {
  return useMutation({ mutationFn: userApi.userAuthService.Login, retry: 0 });
}
export function useUserMfa() {
  return useMutation({
    mutationFn: userApi.userAuthService.VerifyMfa,
    retry: 0,
  });
}
export function useInitialPassword() {
  return useMutation({
    mutationFn: userApi.userAuthService.CompleteInitialPassword,
    retry: 0,
  });
}
