import type { cdnservicev1_Area as CdnArea } from '@cdn/api/cdn/admin';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

export type { CdnArea };
export function fetchCdnAreas(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnAreas', query],
    queryFn: () => cdnApiClient.areaService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnArea(id: string) {
  return cdnApiClient.areaService.Get({ id });
}
export function useCreateCdnArea() {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      cdnApiClient.areaService.Create({ data: values as CdnArea }),
  });
}
export function useUpdateCdnArea() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: {
      id: string;
      revision: string;
      values: Record<string, any>;
    }) =>
      cdnApiClient.areaService.Update({
        id,
        revision,
        data: values as CdnArea,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}
export function useDeleteCdnArea() {
  return useMutation({
    mutationFn: (id: string) => cdnApiClient.areaService.Delete({ id }),
  });
}
