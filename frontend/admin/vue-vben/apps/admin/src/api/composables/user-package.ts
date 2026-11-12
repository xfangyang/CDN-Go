import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

type RevisionKey = { id: string; revision: string };
export type CdnAdjustUserPackageUsageRequest = Parameters<
  typeof cdnApiClient.userPackageService.AdjustUsage
>[0];

export function fetchUserPackages(query: PaginationQuery) {
  return cdnApiClient.userPackageService.List(query.toRawParams());
}

export function fetchUserPackage(id: string) {
  return cdnApiClient.userPackageService.Get({ id });
}

export function useUserPackageStatus() {
  return useMutation({
    mutationFn: ({
      enabled,
      ...request
    }: { enabled: boolean; note?: string } & RevisionKey) => {
      const key = { ...request, note: request.note };
      return enabled
        ? cdnApiClient.userPackageService.Enable(key)
        : cdnApiClient.userPackageService.Disable(key);
    },
  });
}

export function useSyncUserPackage() {
  return useMutation({
    mutationFn: ({ fields, ...key }: { fields: string[] } & RevisionKey) =>
      cdnApiClient.userPackageService.Sync({
        ...key,
        updateMask: makeUpdateMask(fields, false),
      }),
  });
}

export function useAdjustUserPackageUsage() {
  return useMutation({
    mutationFn: (request: CdnAdjustUserPackageUsageRequest) =>
      cdnApiClient.userPackageService.AdjustUsage(request),
    retry: false,
  });
}

export {
  type cdnservicev1_AdminUserPackage as CdnAdminUserPackage,
  type cdnservicev1_UserPackage as CdnUserPackage,
  type cdnservicev1_UserPackageSnapshot as CdnUserPackageSnapshot,
} from '@cdn/api/cdn/admin';
