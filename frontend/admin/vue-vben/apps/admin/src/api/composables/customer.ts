import type {
  cdnservicev1_Customer as CdnCustomer,
  cdnservicev1_UserGroup as CdnUserGroup,
} from '@cdn/api/cdn/admin';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';
import { encryptPassword } from '#/utils';

export type { CdnCustomer, CdnUserGroup };
export const customerStatusOptions = computed(() => [
  { value: 'CUSTOMER_STATUS_ACTIVE', label: $t('cdn.active') },
  { value: 'CUSTOMER_STATUS_DISABLED', label: $t('cdn.disabled') },
]);
export function customerStatusName(value?: string) {
  return value === 'CUSTOMER_STATUS_DISABLED'
    ? $t('cdn.disabled')
    : $t('cdn.active');
}
export function customerStatusColor(value?: string) {
  return value === 'CUSTOMER_STATUS_DISABLED' ? 'red' : 'green';
}
export function fetchCdnCustomers(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnCustomers', query],
    queryFn: () => cdnApiClient.customerService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnGroups(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnGroups', query],
    queryFn: () => cdnApiClient.userGroupService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnCustomer(id: string) {
  return cdnApiClient.customerService.Get({ id });
}
export function fetchCdnGroup(id: string) {
  return cdnApiClient.userGroupService.Get({ id });
}
export function useCreateCdnCustomer() {
  return useMutation({
    mutationFn: (values: Record<string, any>) => {
      const { password, ...data } = values;
      return cdnApiClient.customerService.Create({
        data: data as CdnCustomer,
        password: encryptPassword(password),
      });
    },
  });
}
export function useUpdateCdnCustomer() {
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
      cdnApiClient.customerService.Update({
        id,
        revision,
        data: values as CdnCustomer,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}
export function useCreateCdnGroup() {
  return useMutation({
    mutationFn: (values: Record<string, any>) =>
      cdnApiClient.userGroupService.Create({ data: values as CdnUserGroup }),
  });
}
export function useUpdateCdnGroup() {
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
      cdnApiClient.userGroupService.Update({
        id,
        revision,
        data: values as CdnUserGroup,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}
export function useDeleteCdnGroup() {
  return useMutation({
    mutationFn: (id: string) => cdnApiClient.userGroupService.Delete({ id }),
  });
}
export function useDefaultCdnGroup() {
  return useMutation({
    mutationFn: ({ id, revision }: { id: string; revision: string }) =>
      cdnApiClient.userGroupService.SetDefault({ id, revision }),
  });
}
