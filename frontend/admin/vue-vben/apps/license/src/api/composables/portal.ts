import { useQuery } from '@tanstack/vue-query';

import { apiClient } from '#/api/client';

export function usePortalContent() {
  return useQuery({
    queryKey: ['portal-content'],
    queryFn: async () => {
      try {
        return await apiClient.portal.read();
      } catch (error) {
        console.error('[PortalContent]', error);
        throw error;
      }
    },
    retry: false,
    refetchOnWindowFocus: false,
  });
}
