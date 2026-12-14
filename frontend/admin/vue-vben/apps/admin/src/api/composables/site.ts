// M6-slice S7: administrator site and certificate pages.
import type {
  cdnservicev1_Certificate as CdnCertificate,
  cdnservicev1_Site as CdnSite,
} from '@cdn/api/cdn/admin';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, PaginationQuery } from '#/transport/rest';

export type { CdnCertificate, CdnSite };

export function fetchCdnSites(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnSites', query],
    queryFn: () => cdnApiClient.siteService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnSite(id: string) {
  return cdnApiClient.siteService.Get({ id });
}
export function createCdnSite(data: CdnSite) {
  return cdnApiClient.siteService.Create({ data });
}
export function updateCdnSite(site: CdnSite, paths: string[]) {
  return cdnApiClient.siteService.Update({
    id: site.id,
    revision: site.revision,
    data: site,
    updateMask: makeUpdateMask(paths, false),
  });
}
export function setCdnSiteEnabled(site: CdnSite, enabled: boolean) {
  const request = { id: site.id, revision: site.revision };
  return enabled
    ? cdnApiClient.siteService.Enable(request)
    : cdnApiClient.siteService.Disable(request);
}
export function deleteCdnSite(site: CdnSite) {
  return cdnApiClient.siteService.Delete({
    id: site.id,
    revision: site.revision,
  });
}

export function fetchCdnCertificates(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnCertificates', query],
    queryFn: () => cdnApiClient.certificateService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnCertificate(id: string) {
  return cdnApiClient.certificateService.Get({ id });
}
export function createCdnCertificate(data: CdnCertificate) {
  return cdnApiClient.certificateService.Create({ data });
}
export function updateCdnCertificate(
  row: CdnCertificate,
  data: CdnCertificate,
  paths: string[],
) {
  return cdnApiClient.certificateService.Update({
    id: row.id,
    revision: row.revision,
    data,
    updateMask: makeUpdateMask(paths, false),
  });
}
export function issueCdnCertificate(row: CdnCertificate) {
  return cdnApiClient.certificateService.Issue({
    id: row.id,
    revision: row.revision,
  });
}
// M6-07 / R-CERT-04: one-click certificate for a site.
export function applyCdnSiteCertificate(siteId: string) {
  return cdnApiClient.certificateService.ApplySiteCertificate({
    siteId,
    type: 'CERTIFICATE_TYPE_LETSENCRYPT',
  });
}
export function deleteCdnCertificate(row: CdnCertificate) {
  return cdnApiClient.certificateService.Delete({
    id: row.id,
    revision: row.revision,
  });
}

// M6-02 批量添加 (administrator picks the owner by user ID).
export function batchCreateCdnSites(request: {
  continueOnError: boolean;
  groupId?: string;
  lines: string;
  userId?: string;
  userPackageId: string;
}) {
  return cdnApiClient.siteService.BatchCreate(request);
}

// R-SITE-02 默认设置: GLOBAL, AREA (scope ID = area ID) or USER (user ID).
type CdnSiteDefaultScope = NonNullable<
  Parameters<typeof cdnApiClient.siteService.GetDefaults>[0]['scope']
>;
export const cdnSiteDefaultsApi = {
  get: (scope: string, scopeId: string) =>
    cdnApiClient.siteService.GetDefaults({
      scope: scope as CdnSiteDefaultScope,
      scopeId: scopeId || '0',
    }),
  remove: (scope: string, scopeId: string) =>
    cdnApiClient.siteService.DeleteDefaults({
      scope: scope as CdnSiteDefaultScope,
      scopeId: scopeId || '0',
    }),
  update: (scope: string, scopeId: string, template: CdnSite) =>
    cdnApiClient.siteService.UpdateDefaults({
      defaults: {
        scope: scope as CdnSiteDefaultScope,
        scopeId: scopeId || '0',
        stored: undefined,
        template,
      },
    }),
};
/** The template a new site in this package copies. */
export function resolveCdnSiteDefaults(userPackageId: string) {
  return cdnApiClient.siteService.ResolveDefaults({ userPackageId });
}

// M6-05 批量修改, 解析检测 and 导出.
export const cdnSiteToolsApi = {
  batchUpdate: (request: {
    data: CdnSite;
    items: { id?: string; revision?: string }[];
    paths: string[];
  }) =>
    cdnApiClient.siteService.BatchUpdate({
      data: request.data,
      items: request.items.map((item) => ({
        id: item.id ?? '',
        revision: item.revision ?? '',
      })),
      updateMask: makeUpdateMask(request.paths, false),
    }),
  checkDns: (id: string) => cdnApiClient.siteService.CheckDns({ id }),
};
/** Every site matching the filter, for 导出; at most 10000. */
export async function fetchAllCdnSites(formValues: Record<string, unknown>) {
  const rows: CdnSite[] = [];
  for (let page = 1; page <= 100; page++) {
    const result = await cdnApiClient.siteService.List(
      new PaginationQuery({
        formValues,
        orderBy: ['-id'],
        paging: { page, pageSize: 100 },
      }).toRawParams(),
    );
    rows.push(...(result.items ?? []));
    if ((result.items ?? []).length < 100) break;
  }
  return rows;
}
