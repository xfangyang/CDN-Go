import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';

const service = cdnApiClient.userPackageService;

export const userPackageDeleteModes = {
  packageOnly: 'USER_PACKAGE_DELETE_MODE_PACKAGE_ONLY',
  withResources: 'USER_PACKAGE_DELETE_MODE_WITH_RESOURCES',
} as const;

export type UserPackageDeleteMode =
  (typeof userPackageDeleteModes)[keyof typeof userPackageDeleteModes];

export type UserPackageDeletePreview = Awaited<
  ReturnType<typeof service.PreviewDelete>
>;

export function useUserPackageDeletePreview() {
  return useMutation({
    gcTime: 0,
    mutationFn: (request: Parameters<typeof service.PreviewDelete>[0]) =>
      service.PreviewDelete(request),
    retry: false,
  });
}

export function useDeleteUserPackage() {
  return useMutation({
    gcTime: 0,
    mutationFn: (request: Parameters<typeof service.Delete>[0]) =>
      service.Delete(request),
    retry: false,
  });
}
