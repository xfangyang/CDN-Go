import type { CdnUserPackageSnapshot } from '#/api';

import { $t } from '#/locales';

const snapshotFeatures = [
  'customCcAllowed',
  'websocket',
  'http3',
  'waf',
  'l2',
] as const;

export const snapshotFields = [
  'trafficQuotaBytes',
  'bandwidthLimitBps',
  'connectionLimit',
  'websiteLimit',
  'domainLimit',
  'rootDomainLimit',
  'nonstdPortLimit',
  'streamPortLimit',
  'certLimit',
  ...snapshotFeatures,
] as const satisfies readonly (keyof CdnUserPackageSnapshot)[];

export const snapshotPrices = [
  'priceMonth',
  'priceQuarter',
  'priceYear',
] as const satisfies readonly (keyof CdnUserPackageSnapshot)[];

export type SoldPackageMode = 'detail' | 'disable' | 'enable' | 'sync';

export function snapshotValue(
  snapshot: Partial<CdnUserPackageSnapshot> | undefined,
  field: (typeof snapshotFields)[number],
) {
  if (field === 'websiteLimit') {
    return snapshot?.websiteLimit || $t('packages.unlimited');
  }
  const value = snapshot?.[field];
  if ((snapshotFeatures as readonly string[]).includes(field)) {
    return $t(value ? 'packages.enabled' : 'cdn.disabled');
  }
  return value ?? '0';
}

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
