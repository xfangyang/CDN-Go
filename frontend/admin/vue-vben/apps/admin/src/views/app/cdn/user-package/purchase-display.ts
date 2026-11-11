import type { CdnPackageBillingPeriod } from '#/api';

import { $t, $te } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

export const periodPrice = {
  PACKAGE_BILLING_PERIOD_MONTH: 'priceMonth',
  PACKAGE_BILLING_PERIOD_QUARTER: 'priceQuarter',
  PACKAGE_BILLING_PERIOD_YEAR: 'priceYear',
} as const satisfies Record<
  Exclude<CdnPackageBillingPeriod, 'PACKAGE_BILLING_PERIOD_UNSPECIFIED'>,
  string
>;
export type AssignPeriod = keyof typeof periodPrice;

export const assignPeriods = Object.keys(periodPrice) as AssignPeriod[];

export function isAssignPeriod(value: unknown): value is AssignPeriod {
  return typeof value === 'string' && Object.hasOwn(periodPrice, value);
}

export function assignPeriodLabel(value: AssignPeriod) {
  return $t(`marketing.periods.${value}`);
}

export function validPackageId(
  value: string,
  max = 9_223_372_036_854_775_807n,
) {
  return /^[1-9]\d{0,19}$/.test(value) && BigInt(value) <= max;
}

export function purchaseErrorReason(error: unknown) {
  return error && typeof error === 'object' && 'reason' in error
    ? error.reason
    : undefined;
}

export function reportPurchaseError(error: unknown) {
  console.error(safeCdnRequestError(error));
  const reason = purchaseErrorReason(error);
  if (typeof reason === 'string') {
    const key = `package-purchase.error.${reason}`;
    if ($te(key)) return $t(key);
  }
  return $t('package-purchase.saveFailed');
}
