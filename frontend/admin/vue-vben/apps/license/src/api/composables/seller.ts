import { useQuery } from '@tanstack/vue-query';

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
