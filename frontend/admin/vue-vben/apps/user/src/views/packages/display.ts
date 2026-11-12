import type {
  PackageBillingPeriod,
  PackagePurchaseOptions,
  PackageSelection,
  UserPackage,
  UserPackageOffer,
} from '#/api';

import { $t } from '#/locales';
import { UserApiError } from '#/transport/rest/client';

export const periods = {
  PACKAGE_BILLING_PERIOD_MONTH: 'priceMonth',
  PACKAGE_BILLING_PERIOD_QUARTER: 'priceQuarter',
  PACKAGE_BILLING_PERIOD_YEAR: 'priceYear',
} as const;
type Period = keyof typeof periods;

export type CheckoutChoice = { label: string; price?: string; value: string };
export type CheckoutTarget = {
  category: Exclude<
    PackageSelection['category'],
    'MARKETING_CATEGORY_UNSPECIFIED' | undefined
  >;
  choices: CheckoutChoice[];
  id: string;
  name: string;
};

export function periodChoice(value: Period, price?: string): CheckoutChoice {
  return { label: $t(`packages.periods.${value}`), price, value };
}

export function offerChoices(offer: UserPackageOffer) {
  return (Object.keys(periods) as Period[]).flatMap((period) => {
    const price = offer[periods[period]];
    return price === undefined || price === ''
      ? []
      : [periodChoice(period, price)];
  });
}

function isPeriod(value: string | undefined): value is Period {
  return !!value && Object.hasOwn(periods, value);
}

export function renewalChoices(options: PackagePurchaseOptions | undefined) {
  return (options?.renewalPeriods ?? [])
    .filter((period) => isPeriod(period))
    .map((period) => periodChoice(period));
}

export function checkoutSelection(
  target: CheckoutTarget,
  choice: CheckoutChoice,
  coupon: string,
): PackageSelection {
  const isNew = target.category === 'MARKETING_CATEGORY_NEW';
  const isPack =
    target.category === 'MARKETING_CATEGORY_TRAFFIC_PACK' ||
    target.category === 'MARKETING_CATEGORY_UPGRADE_PACK';
  const period: PackageBillingPeriod | undefined = isPeriod(choice.value)
    ? choice.value
    : undefined;
  if (!isPack && !period) throw new Error('INVALID_PACKAGE_PERIOD');
  const couponCode = coupon.trim();
  return {
    category: target.category,
    ...(couponCode ? { couponCode } : {}),
    packId: isPack ? choice.value : undefined,
    period: isPack ? undefined : period,
    planId: isNew ? target.id : undefined,
    userPackageId: isNew ? undefined : target.id,
  };
}

export function upgradePackType(value?: string) {
  switch (value) {
    case 'UPGRADE_PACK_TYPE_CUSTOM_CC':
    case 'UPGRADE_PACK_TYPE_DOMAIN':
    case 'UPGRADE_PACK_TYPE_NONSTD_PORT':
    case 'UPGRADE_PACK_TYPE_ROOT_DOMAIN':
    case 'UPGRADE_PACK_TYPE_STREAM_PORT':
    case 'UPGRADE_PACK_TYPE_TRAFFIC': {
      return $t(`packages.upgradeTypes.${value}`);
    }
    default: {
      return $t('packages.unknown');
    }
  }
}

export function packageStatus(value?: UserPackage['status']) {
  switch (value) {
    case 'USER_PACKAGE_STATUS_ACTIVE':
    case 'USER_PACKAGE_STATUS_DELETED':
    case 'USER_PACKAGE_STATUS_DISABLED':
    case 'USER_PACKAGE_STATUS_EXPIRED': {
      return $t(`packages.statuses.${value}`);
    }
    default: {
      return $t('packages.unknown');
    }
  }
}

export function dnsStatus(value?: UserPackage['dnsStatus']) {
  switch (value) {
    case 'USER_PACKAGE_DNS_STATUS_CLEANUP_PENDING':
    case 'USER_PACKAGE_DNS_STATUS_PENDING':
    case 'USER_PACKAGE_DNS_STATUS_READY':
    case 'USER_PACKAGE_DNS_STATUS_REMOVED':
    case 'USER_PACKAGE_DNS_STATUS_RETAINED': {
      return $t(`packages.dns.${value}`);
    }
    default: {
      return $t('packages.unknown');
    }
  }
}

export function packageDisableReason(value: string) {
  switch (value) {
    case 'USER_PACKAGE_DISABLE_REASON_ADMIN':
    case 'USER_PACKAGE_DISABLE_REASON_ARREARS':
    case 'USER_PACKAGE_DISABLE_REASON_EXPIRED':
    case 'USER_PACKAGE_DISABLE_REASON_TRAFFIC_EXHAUSTED': {
      return $t(`packages.disableReasons.${value}`);
    }
    default: {
      return $t('packages.unknown');
    }
  }
}

export function limitLabel(value: number | string | undefined) {
  return !value || value === '0' ? $t('packages.unlimited') : value;
}

const knownErrors = {
  CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_CONFLICT: 'pending',
  CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_IN_PROGRESS: 'pending',
  FINANCE_ERROR_REASON_INSUFFICIENT_BALANCE: 'balance',
  IDEMPOTENCY_CONFLICT: 'pending',
  IDEMPOTENCY_IN_PROGRESS: 'pending',
  PACKAGE_ENTITLEMENTS_ERROR_REASON_NOT_APPLICABLE: 'unavailable',
  PACKAGE_ENTITLEMENTS_ERROR_REASON_NOT_FOUND: 'unavailable',
  PACKAGE_MARKETING_ERROR_REASON_COUPON_LIMIT_REACHED: 'couponLimit',
  PACKAGE_MARKETING_ERROR_REASON_COUPON_MIN_AMOUNT: 'couponMinimum',
  PACKAGE_MARKETING_ERROR_REASON_COUPON_UNAVAILABLE: 'coupon',
  PACKAGE_PURCHASE_ERROR_REASON_BILLING_TIME_ZONE_INVALID: 'billingZone',
  PACKAGE_PURCHASE_ERROR_REASON_INVALID_CONFIRMATION: 'quoteInvalid',
  PACKAGE_PURCHASE_ERROR_REASON_INVALID_REQUEST: 'invalid',
  PACKAGE_PURCHASE_ERROR_REASON_PERIOD_UNAVAILABLE: 'unavailable',
  PACKAGE_PURCHASE_ERROR_REASON_PRICE_CHANGED: 'changed',
  USER_PACKAGE_NOT_AVAILABLE: 'unavailable',
  USER_PACKAGE_NOT_FOUND: 'unavailable',
} as const;

export function reportPackageError(error: unknown, fallback: string) {
  const reason = error instanceof UserApiError ? error.reason : undefined;
  // Log the reason and status only. Price conflicts can carry a confirmation.
  console.error(
    '[PackagePortal]',
    error instanceof UserApiError ? error.status : undefined,
    reason || (error instanceof Error ? error.name : 'PACKAGE_REQUEST_FAILED'),
  );
  if (error instanceof Error && error.message === 'INVALID_USER_PACKAGE_NAME') {
    return $t('packages.errors.name');
  }
  const key =
    reason && Object.hasOwn(knownErrors, reason)
      ? knownErrors[reason as keyof typeof knownErrors]
      : undefined;
  return $t(key ? `packages.errors.${key}` : fallback);
}
