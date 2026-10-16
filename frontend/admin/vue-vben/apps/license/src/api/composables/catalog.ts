import { useQuery } from '@tanstack/vue-query';

import { publicClient } from '../public-client';

export async function fetchPublicSite() {
  const result = await publicClient.storeCatalogService.Site({});
  if (!result?.title && !result?.description && !result?.installationGuide)
    return null;
  // Keep only the documented public fields in the public query cache.
  return {
    title: result.title,
    description: result.description,
    installationGuide: result.installationGuide,
  };
}

export function usePublicSite() {
  return useQuery({
    queryKey: ['public', 'site'],
    queryFn: async () => {
      try {
        return await fetchPublicSite();
      } catch (error) {
        console.error('[PublicSite]', error);
        throw error;
      }
    },
    retry: false,
    refetchOnWindowFocus: false,
  });
}

export function useStoreCatalog() {
  return useQuery({
    queryKey: ['public', 'catalog'],
    queryFn: async () => {
      try {
        return await publicClient.storeCatalogService.Packages({});
      } catch (error) {
        console.error('[StoreCatalog]', error);
        throw error;
      }
    },
    retry: false,
  });
}
