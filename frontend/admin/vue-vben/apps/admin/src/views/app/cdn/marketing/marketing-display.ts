import type {
  MarketingCategory,
  MarketingEntry,
} from '#/api/composables/marketing';

import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import { formatPackPrice } from '../pack-entitlements/pack-fields';
import { anyPeriod } from './marketing-fields';

export const categories = [
  'MARKETING_CATEGORY_NEW',
  'MARKETING_CATEGORY_RENEW',
  'MARKETING_CATEGORY_UPGRADE_PACK',
  'MARKETING_CATEGORY_TRAFFIC_PACK',
] satisfies MarketingCategory[];
export const discounts = [
  'MARKETING_DISCOUNT_TYPE_PERCENT',
  'MARKETING_DISCOUNT_TYPE_AMOUNT',
] as const;
export const periods = [
  anyPeriod,
  'PACKAGE_BILLING_PERIOD_MONTH',
  'PACKAGE_BILLING_PERIOD_QUARTER',
  'PACKAGE_BILLING_PERIOD_YEAR',
] as const;

export function categoryName(
  category: MarketingCategory = 'MARKETING_CATEGORY_UNSPECIFIED',
) {
  return $t(`marketing.categories.${category}`);
}

export function formatDiscount(row: MarketingEntry) {
  if (!row.discountValue) return '';
  if (row.discountType === 'MARKETING_DISCOUNT_TYPE_PERCENT') {
    return $t('marketing.payPercent', { value: row.discountValue });
  }
  if (row.discountType === 'MARKETING_DISCOUNT_TYPE_AMOUNT') {
    return $t('marketing.amountOff', {
      value: formatPackPrice(row.discountValue),
    });
  }
  return '';
}

export function formatLimit(value?: string) {
  return value && value !== '0' ? value : $t('marketing.unlimited');
}

const errorMessages = {
  PACKAGE_MARKETING_ERROR_REASON_CONFLICT_REVISION:
    'ui.request.reason.CONFLICT_REVISION',
  PACKAGE_MARKETING_ERROR_REASON_COUPON_CODE_CONFLICT: 'marketing.codeConflict',
  PACKAGE_MARKETING_ERROR_REASON_COUPON_CODE_LOCKED: 'marketing.codeLocked',
  PACKAGE_MARKETING_ERROR_REASON_INVALID_REQUEST: 'marketing.invalidFields',
  PACKAGE_MARKETING_ERROR_REASON_NOT_FOUND: 'marketing.notFound',
} as const;

export function reportMarketingError(error: unknown, fallback: string) {
  const reason =
    error && typeof error === 'object' && 'reason' in error ? error.reason : '';
  if (typeof reason === 'string' && Object.hasOwn(errorMessages, reason)) {
    console.error(safeCdnRequestError(error), reason);
    return $t(errorMessages[reason as keyof typeof errorMessages]);
  }
  console.error(safeCdnRequestError(error));
  if (error instanceof RangeError && error.message === 'INVALID_DATE') {
    return $t('marketing.invalidTime');
  }
  return fallback;
}
