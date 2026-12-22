import { useQuery } from '@tanstack/vue-query';

import { PaginationQuery } from '#/transport/rest/pagination';

import { apiClient } from '../client';

export { useSellerAuth } from '#/stores/seller-auth';
export { PaginationQuery } from '#/transport/rest/pagination';
export { apiClient as sellerApi } from '../client';

export type * from '@cdn/api/license';

export function useSellerOverview() {
  return useQuery({
    queryKey: ['seller', 'overview'],
    queryFn: () => apiClient.overviewService.Get({}),
    retry: false,
  });
}

/** 概览页的“待办”：最近几条待审订单。 / Orders waiting for review. */
export function usePendingOrders(enabled: boolean) {
  return useQuery({
    queryKey: ['seller', 'overview', 'pending-orders'],
    queryFn: () =>
      apiClient.orderService.List(
        new PaginationQuery({
          paging: { page: 1, pageSize: 5 },
          formValues: { status: 'PENDING_REVIEW' },
          orderBy: ['-id'],
        }).toRawParams(),
      ),
    enabled,
    retry: false,
  });
}

/** 概览页的“动态”：最近几次主控校验。 / The latest controller check-ins. */
export function useRecentChecks(enabled: boolean) {
  return useQuery({
    queryKey: ['seller', 'overview', 'recent-checks'],
    queryFn: () =>
      apiClient.checkEventService.List(
        new PaginationQuery({
          paging: { page: 1, pageSize: 6 },
          orderBy: ['-id'],
        }).toRawParams(),
      ),
    enabled,
    retry: false,
  });
}

/** 列表接口每页最多 100 条。 / The list API returns at most 100 rows a page. */
const TERM_PAGE = 100;
const TERM_PAGES = 10;

/**
 * 概览页的到期分布：分页取最近签发的授权，最多 1000 条。
 * Recent licences for the expiry chart, at most ten pages of them.
 */
export function useLicenseTerms(enabled: boolean) {
  return useQuery({
    queryKey: ['seller', 'overview', 'license-terms'],
    queryFn: async () => {
      const items = [];
      let total = 0;
      for (let page = 1; page <= TERM_PAGES; page++) {
        const result = await apiClient.licenseService.List(
          new PaginationQuery({
            paging: { page, pageSize: TERM_PAGE },
            orderBy: ['-id'],
          }).toRawParams(),
        );
        items.push(...(result.items ?? []));
        total = Number(result.total ?? items.length);
        if ((result.items?.length ?? 0) < TERM_PAGE) break;
      }
      return { items, partial: total > items.length };
    },
    enabled,
    retry: false,
  });
}
