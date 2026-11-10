import type {
  cdnservicev1_PackageGroup as CdnPackageGroup,
  cdnservicev1_PackagePlan as CdnPackagePlan,
  cdnservicev1_PackagePlanAssignment as CdnPackagePlanAssignment,
} from '@cdn/api/cdn/admin';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

export type { CdnPackageGroup, CdnPackagePlan, CdnPackagePlanAssignment };

type RevisionKey = { id: string; revision: string };

export function fetchPackageGroups(query: PaginationQuery) {
  return cdnApiClient.packageGroupService.List(query.toRawParams());
}

export function fetchPackagePlans(query: PaginationQuery) {
  return cdnApiClient.packagePlanService.List(query.toRawParams());
}

export function fetchPackagePlan(id: string) {
  return cdnApiClient.packagePlanService.Get({ id });
}

export function fetchPackageAssignments(query: PaginationQuery) {
  return cdnApiClient.packagePlanService.ListAssignments(query.toRawParams());
}

export function useCreatePackageGroup() {
  return useMutation({
    mutationFn: (values: Partial<CdnPackageGroup>) =>
      cdnApiClient.packageGroupService.Create({
        data: values as CdnPackageGroup,
      }),
  });
}

export function useUpdatePackageGroup() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: { values: Partial<CdnPackageGroup> } & RevisionKey) =>
      cdnApiClient.packageGroupService.Update({
        id,
        revision,
        data: values as CdnPackageGroup,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}

export function useDeletePackageGroup() {
  return useMutation({
    mutationFn: (key: RevisionKey) =>
      cdnApiClient.packageGroupService.Delete({ ...key, confirmed: true }),
  });
}

export function useCreatePackagePlan() {
  return useMutation({
    mutationFn: (values: Partial<CdnPackagePlan>) =>
      cdnApiClient.packagePlanService.Create({
        data: values as CdnPackagePlan,
      }),
  });
}

export function useUpdatePackagePlan() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: { values: Partial<CdnPackagePlan> } & RevisionKey) =>
      cdnApiClient.packagePlanService.Update({
        id,
        revision,
        data: values as CdnPackagePlan,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}

export function usePackagePlanStatus() {
  return useMutation({
    mutationFn: ({ enabled, ...key }: { enabled: boolean } & RevisionKey) =>
      enabled
        ? cdnApiClient.packagePlanService.Enable(key)
        : cdnApiClient.packagePlanService.Disable(key),
  });
}

export function usePackageAssignment() {
  return useMutation({
    mutationFn: ({
      grant,
      ...key
    }: { grant: boolean; userId: string } & RevisionKey) =>
      grant
        ? cdnApiClient.packagePlanService.GrantAssignment(key)
        : cdnApiClient.packagePlanService.RevokeAssignment(key),
  });
}
