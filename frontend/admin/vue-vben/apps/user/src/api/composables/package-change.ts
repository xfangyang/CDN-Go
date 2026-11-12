import type { PackageChangeReview } from '@cdn/api';

import type { Ref } from 'vue';
import { computed } from 'vue';

import {
  checkedPackageChangeQuote,
  createPackageChangeAttempts,
} from '@cdn/api';
import { createMyPackageChangeServiceClient } from '@cdn/api/user';
import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { userQueryClient } from '#/plugins/vue-query';
import { useUserAuth } from '#/stores/auth';
import { createUserTransport } from '#/transport/rest/client';
import { toPaginationTotal } from '#/transport/rest/pagination';

const service = userApi.myPackageChangeService;
const attempts = createPackageChangeAttempts();

type PageRequest = Parameters<typeof service.ListTerms>[0];

function useChangePage<Item>(
  kind: 'changes' | 'targets' | 'terms',
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
  fetch: (request: PageRequest) => Promise<{ items?: Item[]; total?: string }>,
) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token && !!id.value),
    queryFn: async () => {
      const result = await fetch({
        id: id.value,
        paging: { page: page.value, pageSize, sorting: [] },
      });
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'userPackageChange',
      auth.sessionVersion,
      id.value,
      kind,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function usePackageChangeTerms(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return useChangePage('terms', id, page, pageSize, (request) =>
    service.ListTerms(request),
  );
}

export function usePackageChangeRecords(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return useChangePage('changes', id, page, pageSize, (request) =>
    service.ListChanges(request),
  );
}

export function usePackageChangeTargets(
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
) {
  return useChangePage('targets', id, page, pageSize, (request) =>
    service.ListTargets(request),
  );
}

export function usePackageChangeAction(id: string) {
  const auth = useUserAuth();
  function scope() {
    return auth.profile?.id && auth.token
      ? JSON.stringify([auth.profile.id, id])
      : undefined;
  }
  return {
    async apply(review: PackageChangeReview) {
      const current = scope();
      const version = auth.sessionVersion;
      if (!current || review.quote.id !== id || review.quote.waive) {
        throw new Error('SESSION_CHANGED');
      }
      const result = await attempts.submit(current, review, (data, key) =>
        createMyPackageChangeServiceClient(
          createUserTransport({ 'Idempotency-Key': key }),
        ).Apply(data),
      );
      if (version !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
      for (const queryKey of [
        ['userPackageChange', version, id],
        ['myPackage', version, id],
        ['myPackages', version],
        ['packagePurchaseOptions', version, id],
        ['myPackagePacks', version, id],
        ['userFinanceBalance', version],
        ['userFinanceOrder', version, result.orderId],
        ['userOverview', version],
      ]) {
        void userQueryClient.invalidateQueries({ queryKey });
      }
      return result;
    },
    pending() {
      const current = scope();
      return current ? attempts.pending(current) : undefined;
    },
    async quote(targetPlanId: string) {
      if (!scope()) throw new Error('SESSION_CHANGED');
      const version = auth.sessionVersion;
      const request = { id, targetPlanId, waive: false };
      const result = await service.Quote({ ...request, revision: undefined });
      if (version !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
      return checkedPackageChangeQuote(result, request);
    },
  };
}
