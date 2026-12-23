// M6-slice S7: the customer's own websites and certificates.
import type {
  cdnservicev1_Certificate as MyCertificate,
  cdnservicev1_Site as MySite,
} from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { $t } from '#/locales';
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
    // 证书在后台签发：有申请中的就每 5 秒刷新一次，结果和失败原因自动出现。
    refetchInterval: (query) =>
      query.state.data?.items.some((site) =>
        ['CERTIFICATE_STATUS_ISSUING', 'CERTIFICATE_STATUS_PENDING'].includes(
          site.certificate?.status ?? '',
        ),
      )
        ? 5000
        : false,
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
/** 列表里显示套餐名用：套餐编号到名称。 */
export async function fetchMyPackageNames() {
  const result = await userApi.myUserPackageService.List(listQuery(1, 100));
  return new Map(
    (result.items ?? []).map((item) => [String(item.id), item.name ?? '']),
  );
}

export async function fetchMySiteChoices() {
  const [certificates, packages, groups, acls, ccGroups, wafs] =
    await Promise.all([
      userApi.myCertificateService.List(listQuery(1, 100)),
      userApi.myUserPackageService.List(listQuery(1, 100)),
      userApi.mySiteService.ListGroups({}),
      userApi.myAclService.List({}),
      userApi.myCcService.ListRuleGroups({}),
      userApi.myWafService.List({}),
    ]);
  // Enabled own and system ACLs and rule groups; the server checks the choice again.
  const enabled = (
    rows: { enabled?: boolean; id?: string; name?: string }[] | undefined,
  ) =>
    (rows ?? [])
      .filter((row) => row.enabled && row.id)
      .map((row) => ({ label: row.name ?? row.id ?? '', value: row.id ?? '' }));
  return {
    acls: enabled(acls.items),
    ccGroups: enabled(ccGroups.items),
    wafLibraries: (wafs.items ?? [])
      .filter((row) => row.id)
      .map((row) => ({
        label: row.system
          ? `${row.name} (${$t('site.systemObject')})`
          : (row.name ?? row.id ?? ''),
        value: row.id ?? '',
      })),
    groups: (groups.items ?? []).map((row) => ({
      label: row.name ?? row.id ?? '',
      value: row.id ?? '',
    })),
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

// R-SITE-02 默认设置: a customer edits only their own USER template.
export const mySiteDefaultsApi = {
  get: () =>
    userApi.mySiteService.GetDefaults({ scope: undefined, scopeId: undefined }),
  remove: () =>
    userApi.mySiteService.DeleteDefaults({
      scope: undefined,
      scopeId: undefined,
    }),
  update: (_scope: string, _scopeId: string, template: MySite) =>
    userApi.mySiteService.UpdateDefaults({
      defaults: {
        scope: undefined,
        scopeId: undefined,
        stored: undefined,
        template,
      },
    }),
};

export const mySiteApi = {
  /** The template a new site in this package copies. / R-SITE-02 */
  resolveDefaults: (userPackageId: string) =>
    userApi.mySiteService.ResolveDefaults({ userPackageId }),
  batchCreate: (request: {
    continueOnError: boolean;
    groupId?: string;
    lines: string;
    userPackageId: string;
  }) => userApi.mySiteService.BatchCreate(request),
  createGroup: (name: string) =>
    userApi.mySiteService.CreateGroup({
      data: { id: undefined, name, siteCount: undefined },
    }),
  listGroups: () => userApi.mySiteService.ListGroups({}),
  removeGroup: (id: string) => userApi.mySiteService.DeleteGroup({ id }),
  renameGroup: (id: string, name: string) =>
    userApi.mySiteService.UpdateGroup({ id, name }),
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
  // M6-07 / R-CERT-04: one-click certificate for a site.
  applySite: (siteId: string) =>
    userApi.myCertificateService.ApplySiteCertificate({
      siteId,
      type: 'CERTIFICATE_TYPE_LETSENCRYPT',
    }),
  issue: (row: MyCertificate) =>
    userApi.myCertificateService.Issue({ id: row.id, revision: row.revision }),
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

// M6-05 批量修改, 解析检测 and 导出.
export const mySiteToolsApi = {
  batchUpdate: (request: {
    data: MySite;
    items: { id?: string; revision?: string }[];
    paths: string[];
  }) =>
    userApi.mySiteService.BatchUpdate({
      data: request.data,
      items: request.items.map((item) => ({
        id: item.id ?? '',
        revision: item.revision ?? '',
      })),
      updateMask: request.paths.join(','),
    }),
  checkDns: (id: string) => userApi.mySiteService.CheckDns({ id }),
  // R-SITE-13：用本人的 DNS API 添加解析，只新增不改不删。
  resolveDns: (id: string) =>
    userApi.myDNSAPIService.ResolveSite({ siteId: id }),
};
/** Every own site, for 导出; at most 10000. */
export async function fetchAllMySites() {
  const rows: MySite[] = [];
  for (let page = 1; page <= 100; page++) {
    const result = await userApi.mySiteService.List(listQuery(page, 100));
    rows.push(...(result.items ?? []));
    if ((result.items ?? []).length < 100) break;
  }
  return rows;
}
