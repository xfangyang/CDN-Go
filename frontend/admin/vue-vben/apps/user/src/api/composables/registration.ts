import { useMutation, useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { encryptPassword } from '#/utils/crypto';

export function useRegistrationConfiguration() {
  return useQuery({
    queryKey: ['user', 'registration'],
    queryFn: () => userApi.registrationService.Configuration({}),
    retry: false,
  });
}
export function useRegisterCustomer() {
  return useMutation({
    mutationFn: async (values: Record<string, any>) =>
      userApi.registrationService.Register({
        username: values.username,
        email: values.email,
        code: values.code,
        nickname: values.nickname || '',
        password: await encryptPassword(values.password),
      }),
  });
}
export function useRegistrationCode() {
  return useMutation({
    mutationFn: (email: string) =>
      userApi.registrationService.SendRegistrationCode({ email }),
  });
}
export function useForgotPassword() {
  return useMutation({
    mutationFn: (email: string) =>
      userApi.registrationService.ForgotPassword({ email }),
  });
}
export function useResetPassword() {
  return useMutation({
    mutationFn: async (values: Record<string, any>) =>
      userApi.registrationService.ResetPassword({
        email: values.email,
        code: values.code,
        newPassword: await encryptPassword(values.newPassword),
      }),
  });
}
export function useCustomerProfile() {
  return useQuery({
    queryKey: ['user', 'profile'],
    queryFn: () => userApi.registrationService.Profile({}),
    retry: false,
  });
}
export function useBindingCode() {
  return useMutation({
    mutationFn: (email: string) =>
      userApi.registrationService.SendBindingCode({ email }),
  });
}
export function useBindCustomerEmail() {
  return useMutation({
    mutationFn: async (values: Record<string, any>) =>
      userApi.registrationService.BindEmail({
        email: values.email,
        code: values.code,
        currentPassword: await encryptPassword(values.currentPassword),
      }),
  });
}
