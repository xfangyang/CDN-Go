import type {
  cdnservicev1_Coupon as CdnCoupon,
  cdnservicev1_CouponUsage as CdnCouponUsage,
  cdnservicev1_MarketingRule as CdnMarketingRule,
  cdnservicev1_MarketingCategory as MarketingCategory,
  cdnservicev1_MarketingDiscountType as MarketingDiscountType,
  cdnservicev1_PackageBillingPeriod as PackageBillingPeriod,
} from '@cdn/api/cdn/admin';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

export type {
  CdnCouponUsage,
  MarketingCategory,
  MarketingDiscountType,
  PackageBillingPeriod,
};

export type MarketingKind = 'coupons' | 'rules';
export type MarketingEntry = CdnCoupon | CdnMarketingRule;
export type MarketingFields = Partial<
  Pick<
    CdnCoupon & CdnMarketingRule,
    | 'categories'
    | 'category'
    | 'code'
    | 'discountType'
    | 'discountValue'
    | 'duration'
    | 'endsAt'
    | 'minAmount'
    | 'name'
    | 'perUserLimit'
    | 'planIds'
    | 'priority'
    | 'startsAt'
    | 'totalLimit'
    | 'userGroupIds'
  >
>;
type RevisionKey = { id: string; revision: string };
type SaveEntry =
  | { key: RevisionKey; values: MarketingFields }
  | { key?: never; values: { enabled: boolean } & MarketingFields };

function marketingService(kind: MarketingKind) {
  return kind === 'rules'
    ? cdnApiClient.marketingRuleService
    : cdnApiClient.couponService;
}

export function fetchMarketingCatalog(
  kind: MarketingKind,
  query: PaginationQuery,
) {
  return marketingService(kind).List(query.toRawParams());
}

export function fetchMarketingEntry(kind: MarketingKind, id: string) {
  return marketingService(kind).Get({ id });
}

export function fetchCouponUsages(query: PaginationQuery) {
  return cdnApiClient.couponService.ListUsages(query.toRawParams());
}

export function useSaveMarketingEntry(kind: MarketingKind) {
  return useMutation({
    mutationFn: ({ key, values }: SaveEntry): Promise<MarketingEntry> => {
      const service = marketingService(kind);
      const data = values as CdnCoupon & CdnMarketingRule;
      return key
        ? service.Update({
            ...key,
            data,
            updateMask: makeUpdateMask(Object.keys(values), false),
          })
        : service.Create({ data });
    },
  });
}

export function useMarketingStatus(kind: MarketingKind) {
  return useMutation({
    mutationFn: ({
      enabled,
      ...key
    }: { enabled: boolean } & RevisionKey): Promise<MarketingEntry> =>
      enabled
        ? marketingService(kind).Enable(key)
        : marketingService(kind).Disable(key),
  });
}
