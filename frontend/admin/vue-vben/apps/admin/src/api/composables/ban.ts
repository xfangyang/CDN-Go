// M7-07: every site's block log for the administrator, with unblocking and statistics.
import type {
  cdnservicev1_Ban as CdnBan,
  cdnservicev1_BanStats as CdnBanStats,
  cdnservicev1_BanView as CdnBanView,
} from '@cdn/api/cdn/admin';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';

export type { CdnBan, CdnBanStats, CdnBanView };

export interface CdnBanFilter {
  ip?: string;
  siteId?: string;
  userId?: string;
}

function clean(value?: string) {
  const text = value?.trim();
  return text || undefined;
}

export function cdnBanRequest(
  view: CdnBanView,
  filter: CdnBanFilter,
  page: number,
  pageSize: number,
) {
  return {
    ip: clean(filter.ip),
    page,
    pageSize,
    siteId: clean(filter.siteId),
    userId: clean(filter.userId),
    view,
  };
}

export function fetchCdnBans(
  view: CdnBanView,
  filter: CdnBanFilter,
  page: number,
  pageSize: number,
) {
  return queryClient.fetchQuery({
    queryKey: ['cdnBans', view, filter, page, pageSize],
    queryFn: () =>
      cdnApiClient.banService.List(cdnBanRequest(view, filter, page, pageSize)),
    staleTime: 0,
    retry: 0,
  });
}

export function fetchCdnBanStats(filter: CdnBanFilter, days: number) {
  return queryClient.fetchQuery({
    queryKey: ['cdnBanStats', filter, days],
    queryFn: () =>
      cdnApiClient.banService.Stats({
        days,
        siteId: clean(filter.siteId),
        userId: clean(filter.userId),
      }),
    staleTime: 0,
    retry: 0,
  });
}

export function unblockCdnBanIp(siteId: string, ip: string) {
  return cdnApiClient.banService.Unblock({
    ip,
    kind: 'UNBLOCK_KIND_IP',
    siteId,
  });
}

export function unblockCdnBanSite(siteId: string) {
  return cdnApiClient.banService.Unblock({
    ip: undefined,
    kind: 'UNBLOCK_KIND_SITE',
    siteId,
  });
}
