import type {
  cdnservicev1_PackageBillingPeriod as PackageBillingPeriod,
  cdnservicev1_PackagePurchaseResult as PackagePurchaseResult,
  cdnservicev1_PackagePurchaseQuote as PackageQuote,
  cdnservicev1_PackagePurchaseSelection as PackageSelection,
  cdnservicev1_UserPackage as UserPackage,
  cdnservicev1_PackageOffer as UserPackageOffer,
} from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed, shallowReactive } from 'vue';

import { createMyPackagePurchaseServiceClient } from '@cdn/api/user';
import { useMutation, useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { userQueryClient } from '#/plugins/vue-query';
import { useUserAuth } from '#/stores/auth';
import { createUserTransport, UserApiError } from '#/transport/rest/client';
import {
  PaginationQuery,
  toPaginationTotal,
} from '#/transport/rest/pagination';

export type {
  PackageBillingPeriod,
  PackagePurchaseResult,
  PackageSelection,
  UserPackage,
  UserPackageOffer,
};

export type PackagePurchaseOptions = Awaited<
  ReturnType<typeof userApi.myUserPackageService.GetPurchaseOptions>
>;

export function fetchMyPackages(query: PaginationQuery) {
  return userApi.myUserPackageService.List(query.toRawParams());
}

export function useMyPackages(page: Ref<number>, pageSize: number) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await fetchMyPackages(
        new PaginationQuery({
          orderBy: ['-id'],
          paging: { page: page.value, pageSize },
        }),
      );
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'myPackages',
      auth.sessionVersion,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useUserPackage(id: Ref<string | undefined>) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token && !!id.value),
    queryFn: () => userApi.myUserPackageService.Get({ id: id.value }),
    queryKey: computed(() => ['myPackage', auth.sessionVersion, id.value]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function usePackagePurchaseOptions(id: Ref<string | undefined>) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token && !!id.value),
    queryFn: () =>
      userApi.myUserPackageService.GetPurchaseOptions({ id: id.value }),
    queryKey: computed(() => [
      'packagePurchaseOptions',
      auth.sessionVersion,
      id.value,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

type PackPageRequest = Parameters<
  typeof userApi.myUserPackageService.ListTrafficPackOffers
>[0];
type UpgradeOfferPage = Awaited<
  ReturnType<typeof userApi.myUserPackageService.ListUpgradePackOffers>
>;
type TrafficOfferPage = Awaited<
  ReturnType<typeof userApi.myUserPackageService.ListTrafficPackOffers>
>;

export type UpgradePackOffer = NonNullable<UpgradeOfferPage['items']>[number];
export type TrafficPackOffer = NonNullable<TrafficOfferPage['items']>[number];

function usePackPage<T>(
  key: string,
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
  fetch: (request: PackPageRequest) => Promise<{
    items: T[] | undefined;
    total: string | undefined;
  }>,
) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token && !!id.value),
    queryFn: async () => {
      const query = new PaginationQuery({
        paging: { page: page.value, pageSize },
      });
      const result = await fetch({
        id: id.value,
        paging: { ...query.toRawParams(), orderBy: undefined },
      });
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'myPackagePacks',
      auth.sessionVersion,
      id.value,
      key,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useTrafficPackOffers(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return usePackPage('trafficOffers', id, page, pageSize, (request) =>
    userApi.myUserPackageService.ListTrafficPackOffers(request),
  );
}

export function useUpgradePackOffers(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return usePackPage('upgradeOffers', id, page, pageSize, (request) =>
    userApi.myUserPackageService.ListUpgradePackOffers(request),
  );
}

export function useOwnedTrafficPacks(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return usePackPage('ownedTraffic', id, page, pageSize, (request) =>
    userApi.myUserPackageService.ListOwnedTrafficPacks(request),
  );
}

export function useOwnedUpgradePacks(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return usePackPage('ownedUpgrades', id, page, pageSize, (request) =>
    userApi.myUserPackageService.ListOwnedUpgradePacks(request),
  );
}

type RenameRequest = Parameters<typeof userApi.myUserPackageService.Rename>[0];

export function useRenamePackage() {
  const auth = useUserAuth();
  return useMutation({
    async mutationFn(request: RenameRequest) {
      const version = auth.sessionVersion;
      const result = await userApi.myUserPackageService.Rename(request);
      if (version !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
      if (!result.id || result.id !== request.id) {
        throw new Error('PACKAGE_RENAME_RESULT_MISSING');
      }
      userQueryClient.setQueryData(['myPackage', version, result.id], result);
      void userQueryClient.invalidateQueries({
        queryKey: ['myPackages', version],
      });
      return result;
    },
    retry: false,
  });
}

export function usePackageOffers(page: Ref<number>, pageSize: number) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const query = new PaginationQuery({
        paging: { page: page.value, pageSize },
      });
      // Preserve the catalog's configured group and plan order.
      const result = await userApi.packageCatalogService.List({
        ...query.toRawParams(),
        orderBy: undefined,
      });
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'packageOffers',
      auth.sessionVersion,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

type CheckedQuote = {
  [Key in keyof PackageQuote]-?: NonNullable<PackageQuote[Key]>;
};

const quoteAmounts = [
  'afterMarketingAmount',
  'couponDiscountAmount',
  'discountAmount',
  'marketingDiscountAmount',
  'originalAmount',
  'payableAmount',
] as const;

export function checkedPackageQuote(value: unknown): CheckedQuote {
  if (typeof value !== 'object' || !value) {
    throw new Error('INVALID_PACKAGE_QUOTE');
  }
  const quote = value as Record<string, unknown>;
  if (
    quote.currency !== 'USDT' ||
    typeof quote.confirmation !== 'string' ||
    !quote.confirmation ||
    quoteAmounts.some((key) => {
      const amount = quote[key];
      return typeof amount !== 'string' || !/^\d+\.\d{6}$/.test(amount);
    })
  ) {
    throw new Error('INVALID_PACKAGE_QUOTE');
  }
  return value as CheckedQuote;
}

export const priceChangedReason = 'PACKAGE_PURCHASE_ERROR_REASON_PRICE_CHANGED';

export function normalizeUserPackageName(value: string, allowEmpty = false) {
  const name = value
    .replace(/^\p{White_Space}+/u, '')
    .replace(/(\P{White_Space})\p{White_Space}+$/u, '$1');
  if (
    (!allowEmpty && !name) ||
    new TextEncoder().encode(name).length > 128 ||
    name.includes('\0')
  ) {
    throw new Error('INVALID_USER_PACKAGE_NAME');
  }
  return name;
}

export function changedPackageQuote(error: unknown) {
  if (
    !(error instanceof UserApiError) ||
    error.status !== 409 ||
    error.reason !== priceChangedReason
  ) {
    return;
  }
  return checkedPackageQuote(JSON.parse(error.metadata.quote ?? 'null'));
}

export type PackageReview = {
  choice: string;
  name?: string;
  quote: CheckedQuote;
  selection: PackageSelection;
  target: string;
};

type Attempt = {
  key: string;
  review: PackageReview;
  uncertain: boolean;
};

// Keep an unresolved write in memory for this customer across drawers.
// The original reviewed body and key are required to replay a committed result.
const attempts = shallowReactive(new Map<number, Attempt>());

function definitiveFailure(error: unknown, wasUncertain: boolean) {
  if (
    !(error instanceof UserApiError) ||
    error.status >= 500 ||
    error.status === 408
  ) {
    return false;
  }
  if (wasUncertain && [401, 403, 404].includes(error.status)) return false;
  return ![
    'CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_CONFLICT',
    'CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_IN_PROGRESS',
    'IDEMPOTENCY_CONFLICT',
    'IDEMPOTENCY_IN_PROGRESS',
  ].includes(error.reason ?? '');
}

export function usePackageCheckout() {
  const auth = useUserAuth();
  return {
    async checkout(review: PackageReview) {
      const owner = auth.profile?.id;
      if (!owner || !auth.token) throw new Error('SESSION_CHANGED');
      const version = auth.sessionVersion;
      const previous = attempts.get(owner);
      if (previous && previous.review !== review) {
        throw new Error('PENDING_PACKAGE_CHECKOUT');
      }
      const attempt = previous ?? {
        key: crypto.randomUUID(),
        review,
        uncertain: false,
      };
      attempts.set(owner, attempt);
      try {
        const client = createMyPackagePurchaseServiceClient(
          createUserTransport({ 'Idempotency-Key': attempt.key }),
        );
        const result = await client.Checkout({
          confirmation: review.quote.confirmation,
          name: review.name,
          selection: review.selection,
        });
        if (!result.order?.orderNo || !result.package?.id) {
          throw new Error('PACKAGE_CHECKOUT_RESULT_MISSING');
        }
        if (attempts.get(owner) === attempt) attempts.delete(owner);
        void userQueryClient.invalidateQueries({
          queryKey: ['myPackages', version],
        });
        void userQueryClient.invalidateQueries({
          queryKey: ['myPackage', version, result.package.id],
        });
        void userQueryClient.invalidateQueries({
          queryKey: ['packagePurchaseOptions', version, result.package.id],
        });
        void userQueryClient.invalidateQueries({
          queryKey: ['myPackagePacks', version, result.package.id],
        });
        return result;
      } catch (error) {
        if (attempts.get(owner) === attempt) {
          if (definitiveFailure(error, attempt.uncertain))
            attempts.delete(owner);
          else attempt.uncertain = true;
        }
        throw error;
      }
    },
    pending() {
      const owner = auth.profile?.id;
      return owner && auth.token ? attempts.get(owner)?.review : undefined;
    },
    async quote(selection: PackageSelection) {
      return checkedPackageQuote(
        await userApi.myPackagePurchaseService.Quote(selection),
      );
    },
  };
}
