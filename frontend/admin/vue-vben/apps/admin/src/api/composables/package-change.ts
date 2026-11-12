import type { PackageChangeReview } from '@cdn/api';
import type { cdnservicev1_PackageChange as PackageChange } from '@cdn/api/cdn/admin';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useUserStore } from '@vben/stores';

import {
  checkedPackageChangeQuote,
  createPackageChangeAttempts,
} from '@cdn/api';
import { createPackageChangeServiceClient } from '@cdn/api/cdn/admin';
import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { transport } from '#/api/client';
import { queryClient } from '#/plugins/vue-query';
import { requestApi, toPaginationTotal } from '#/transport/rest';

import { packageSwitchInProgress } from './package-change-progress';

const service = cdnApiClient.packageChangeService;
const attempts = createPackageChangeAttempts();

type PageRequest = Parameters<typeof service.ListTerms>[0];

function useChangePage<Item>(
  kind: 'changes' | 'targets' | 'terms',
  id: Ref<string | undefined>,
  page: Ref<number>,
  pageSize: number,
  fetch: (request: PageRequest) => Promise<{ items?: Item[]; total?: string }>,
  poll?: (item: Item) => boolean,
) {
  const actor = useUserStore();
  return useQuery({
    enabled: computed(() => !!id.value),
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
      'adminPackageChange',
      actor.userInfo?.id,
      id.value,
      kind,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    refetchInterval: (query) =>
      poll && query.state.data?.items.some((item) => poll(item))
        ? 15_000
        : false,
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
  return useChangePage<PackageChange>(
    'changes',
    id,
    page,
    pageSize,
    (request) => service.ListChanges(request),
    packageSwitchInProgress,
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

export function useRetryPackageChange() {
  const actor = useUserStore();
  return useMutation({
    async mutationFn(request: Parameters<typeof service.Retry>[0]) {
      const operator = actor.userInfo?.id;
      if (!operator || !request.id || !request.changeId)
        throw new Error('PACKAGE_CHANGE_RETRY_SCOPE_REQUIRED');
      const result = await service.Retry(request);
      if (actor.userInfo?.id !== operator) throw new Error('SESSION_CHANGED');
      if (result.id !== request.changeId)
        throw new Error('PACKAGE_CHANGE_RETRY_RESULT_MISMATCH');
      await queryClient.invalidateQueries({
        queryKey: ['adminPackageChange', operator, request.id],
      });
      return result;
    },
    retry: false,
  });
}

export function usePackageChangeAction(id: string) {
  const actor = useUserStore();
  function scope() {
    return actor.userInfo?.id
      ? JSON.stringify([actor.userInfo.id, id])
      : undefined;
  }
  return {
    async apply(review: PackageChangeReview) {
      const current = scope();
      if (!current || review.quote.id !== id)
        throw new Error('SESSION_CHANGED');
      const operator = actor.userInfo?.id;
      const result = await attempts.submit(current, review, (data, key) =>
        createPackageChangeServiceClient({
          ...transport,
          unary(path, method, body) {
            return requestApi({
              body,
              headers: { 'Idempotency-Key': key },
              method,
              path,
            });
          },
        }).Apply(data),
      );
      if (scope() !== current) throw new Error('SESSION_CHANGED');
      void queryClient.invalidateQueries({
        queryKey: ['adminPackageChange', operator, id],
      });
      return result;
    },
    pending() {
      const current = scope();
      return current ? attempts.pending(current) : undefined;
    },
    async quote(targetPlanId: string, waive: boolean) {
      const current = scope();
      if (!current) throw new Error('SESSION_CHANGED');
      const request = { id, targetPlanId, waive };
      const result = await service.Quote({ ...request, revision: undefined });
      if (scope() !== current) throw new Error('SESSION_CHANGED');
      return checkedPackageChangeQuote(result, request);
    },
  };
}
