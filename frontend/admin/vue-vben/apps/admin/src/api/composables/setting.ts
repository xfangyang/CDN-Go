import type {
  cdnservicev1_MailSetting as CdnMailSetting,
  cdnservicev1_RegistrationSetting as CdnRegistrationSetting,
} from '@cdn/api/cdn/admin';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask } from '#/transport/rest';

export type { CdnMailSetting, CdnRegistrationSetting };
export function useCdnRegistrationSetting() {
  return useQuery({
    queryKey: ['cdnRegistrationSettings'],
    queryFn: () => cdnApiClient.settingService.GetRegistration({}),
    retry: false,
    refetchOnWindowFocus: false,
  });
}
export function useCdnMailSetting() {
  return useQuery({
    queryKey: ['cdnMailSettings'],
    queryFn: () => cdnApiClient.settingService.GetMail({}),
    retry: false,
    refetchOnWindowFocus: false,
  });
}
export function useUpdateCdnRegistration() {
  return useMutation({
    mutationFn: ({
      enabled,
      revision,
    }: {
      enabled: boolean;
      revision: string;
    }) =>
      cdnApiClient.settingService.UpdateRegistration({
        data: { enabled } as CdnRegistrationSetting,
        revision,
        updateMask: makeUpdateMask(['enabled'], false),
      }),
  });
}
export function useUpdateCdnMail() {
  return useMutation({
    mutationFn: ({
      values,
      revision,
    }: {
      revision: string;
      values: Record<string, any>;
    }) => {
      const { password, ...data } = values;
      return cdnApiClient.settingService.UpdateMail({
        data: data as CdnMailSetting,
        password,
        revision,
        updateMask: makeUpdateMask(Object.keys(values), false),
      });
    },
  });
}
export function useTestCdnMail() {
  return useMutation({
    mutationFn: (email: string) =>
      cdnApiClient.settingService.TestMail({ email }),
  });
}
