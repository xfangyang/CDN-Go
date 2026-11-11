import type { CdnUserPackageSnapshot } from '#/api';

import { $t } from '#/locales';

export const snapshotFields = [
  'trafficQuotaBytes',
  'bandwidthLimitBps',
  'connectionLimit',
  'domainLimit',
  'rootDomainLimit',
  'nonstdPortLimit',
  'streamPortLimit',
  'certLimit',
  'customCcAllowed',
  'websocket',
  'http3',
  'waf',
  'l2',
] as const satisfies readonly (keyof CdnUserPackageSnapshot)[];

export const snapshotPrices = [
  'priceMonth',
  'priceQuarter',
  'priceYear',
] as const satisfies readonly (keyof CdnUserPackageSnapshot)[];

export type SoldPackageMode = 'detail' | 'disable' | 'enable' | 'sync';

export function packageStatus(value?: string) {
  const key = value?.replace('USER_PACKAGE_STATUS_', '').toLowerCase();
  return $t(`soldPackages.status.${key || 'unspecified'}`);
}

export function packageDNSStatus(value?: string) {
  const key = value?.replace('USER_PACKAGE_DNS_STATUS_', '').toLowerCase();
  return $t(`soldPackages.dns.${key || 'unspecified'}`);
}

export function packageDisableReason(value: string) {
  const key = value.replace('USER_PACKAGE_DISABLE_REASON_', '').toLowerCase();
  return $t(`soldPackages.reason.${key}`);
}
