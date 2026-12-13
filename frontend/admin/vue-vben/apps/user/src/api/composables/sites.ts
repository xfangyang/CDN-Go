// M6-slice S7: the customer's own websites and certificates.
import type {
  cdnservicev1_Certificate as MyCertificate,
  cdnservicev1_Site as MySite,
} from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';
import {
  PaginationQuery,
  toPaginationTotal,
} from '#/transport/rest/pagination';

export type { MyCertificate, MySite };

function listQuery(page: number, pageSize: number) {
  return new PaginationQuery({
    orderBy: ['-id'],
    paging: { page, pageSize },
  }).toRawParams();
}

export function useMySites(page: Ref<number>, pageSize: number) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await userApi.mySiteService.List(
        listQuery(page.value, pageSize),
      );
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'mySites',
      auth.sessionVersion,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useMyCertificates(page: Ref<number>, pageSize: number) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await userApi.myCertificateService.List(
        listQuery(page.value, pageSize),
      );
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'myCertificates',
      auth.sessionVersion,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Options for the site editor: every own certificate and package. */
export async function fetchMySiteChoices() {
  const [certificates, packages] = await Promise.all([
    userApi.myCertificateService.List(listQuery(1, 100)),
    userApi.myUserPackageService.List(listQuery(1, 100)),
  ]);
  return {
    certificates: (certificates.items ?? []).map((row) => ({
      label: `${row.name || row.id} (${(row.domains ?? []).join(', ')})`,
      value: row.id ?? '',
    })),
    packages: (packages.items ?? []).map((row) => ({
      label: `${row.name ?? row.id} · ${row.cnameFqdn ?? ''}`,
      value: row.id ?? '',
    })),
  };
}

export const mySiteApi = {
  create: (data: MySite) => userApi.mySiteService.Create({ data }),
  get: (id: string) => userApi.mySiteService.Get({ id }),
  remove: (row: MySite) =>
    userApi.mySiteService.Delete({ id: row.id, revision: row.revision }),
  setEnabled: (row: MySite, enabled: boolean) => {
    const request = { id: row.id, revision: row.revision };
    return enabled
      ? userApi.mySiteService.Enable(request)
      : userApi.mySiteService.Disable(request);
  },
  update: (data: MySite, paths: string[]) =>
    userApi.mySiteService.Update({
      data,
      id: data.id,
      revision: data.revision,
      updateMask: paths.join(','),
    }),
};

export const myCertificateApi = {
  create: (data: MyCertificate) =>
    userApi.myCertificateService.Create({ data }),
  get: (id: string) => userApi.myCertificateService.Get({ id }),
  remove: (row: MyCertificate) =>
    userApi.myCertificateService.Delete({ id: row.id, revision: row.revision }),
  update: (row: MyCertificate, data: MyCertificate, paths: string[]) =>
    userApi.myCertificateService.Update({
      data,
      id: row.id,
      revision: row.revision,
      updateMask: paths.join(','),
    }),
};
