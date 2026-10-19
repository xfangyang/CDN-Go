import { i18n } from '@vben/locales';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';

export function useMasterLicense() {
  return useQuery({
    queryKey: ['masterLicense'],
    queryFn: () => cdnApiClient.masterLicenseService.Get({}),
    refetchInterval: 30_000,
    retry: false,
  });
}
export function useActivateMasterLicense() {
  return useMutation({
    gcTime: 0,
    mutationFn: (activationCode: string) =>
      cdnApiClient.masterLicenseService.Activate({ activationCode }),
  });
}
export function useCheckMasterLicense() {
  return useMutation({
    mutationFn: () => cdnApiClient.masterLicenseService.Check({}),
  });
}
export function licenseModeName(mode?: string) {
  return (mode || 'LICENSE_RUN_MODE_UNACTIVATED').replace(
    'LICENSE_RUN_MODE_',
    '',
  );
}
export function licenseModeColor(mode?: string) {
  switch (licenseModeName(mode)) {
    case 'FULL': {
      return 'green';
    }
    case 'FULL_WARNING': {
      return 'orange';
    }
    default: {
      return 'red';
    }
  }
}

export { type cdnservicev1_MasterLicenseStatus as MasterLicenseStatus } from '@cdn/api/cdn/admin';

export function licenseDate(value?: string, timeZone = 'Asia/Shanghai') {
  if (!value) return '—';
  return new Intl.DateTimeFormat(i18n.global.locale.value, {
    timeZone,
    dateStyle: 'medium',
    timeStyle: 'medium',
    hour12: false,
  }).format(new Date(value));
}
