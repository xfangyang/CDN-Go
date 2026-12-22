import { computed } from 'vue';

import { useUserStore } from '@vben/stores';

import { useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { PaginationQuery } from '#/transport/rest';

export function useAdminOverview() {
  const user = useUserStore();
  return useQuery({
    queryKey: computed(() => ['adminPortalOverview', user.userInfo?.id]),
    queryFn: () => cdnApiClient.cdnAdminPortalService.GetOverview({}),
    retry: false,
    refetchOnWindowFocus: false,
  });
}

// ---- 服务概览的运营指标 / Operations metrics on the overview ----
// 各项独立查询：某一项失败只让该卡片显示“—”，不会被当成 0 误导运营者。
// Each metric is its own query: a failure shows "—" for that card, never a misleading 0.
// 后端单页上限 100（listquery.MaxPageSize），超过会返回 400；这里逐页取完，最多 20 页。
// Backend caps a page at 100; fetch page by page (at most 20 pages) so counts stay exact.
async function fetchAllPages<T>(
  list: (params: ReturnType<PaginationQuery['toRawParams']>) => Promise<{
    items?: T[];
    total?: string;
  }>,
) {
  const items: T[] = [];
  let total = 0;
  for (let page = 1; page <= 20; page++) {
    const result = await list(
      new PaginationQuery({
        orderBy: ['id'],
        paging: { page, pageSize: 100 },
      }).toRawParams(),
    );
    const batch = result.items ?? [];
    items.push(...batch);
    total = Number(result.total ?? items.length) || items.length;
    if (batch.length < 100 || items.length >= total) break;
  }
  return { items, total };
}

export function useOverviewNodes() {
  return useQuery({
    queryKey: ['overviewNodes'],
    queryFn: async () => {
      const result = await fetchAllPages((params) =>
        cdnApiClient.nodeService.List(params),
      );
      const items = result.items;
      return {
        total: result.total,
        enabled: items.filter((n) => n.status === 'NODE_STATUS_ENABLED').length,
        online: items.filter(
          (n) => n.status === 'NODE_STATUS_ENABLED' && n.online,
        ).length,
        offline: items.filter(
          (n) => n.status === 'NODE_STATUS_ENABLED' && !n.online,
        ).length,
      };
    },
    retry: false,
    refetchOnWindowFocus: false,
    refetchInterval: 30_000,
  });
}

export function useOverviewSites() {
  return useQuery({
    queryKey: ['overviewSites'],
    queryFn: async () => {
      const result = await fetchAllPages((params) =>
        cdnApiClient.siteService.List(params),
      );
      const items = result.items;
      return {
        total: result.total,
        enabled: items.filter((s) => s.status === 'SITE_STATUS_ENABLED').length,
      };
    },
    retry: false,
    refetchOnWindowFocus: false,
  });
}

export function useOverviewCertificates() {
  return useQuery({
    queryKey: ['overviewCertificates'],
    queryFn: async () => {
      const result = await fetchAllPages((params) =>
        cdnApiClient.certificateService.List(params),
      );
      const items = result.items;
      return {
        total: result.total,
        expiring: items.filter(
          (c) =>
            c.status === 'CERTIFICATE_STATUS_EXPIRING' ||
            c.status === 'CERTIFICATE_STATUS_EXPIRED',
        ).length,
        failed: items.filter((c) => c.status === 'CERTIFICATE_STATUS_FAILED')
          .length,
      };
    },
    retry: false,
    refetchOnWindowFocus: false,
  });
}

export function useOverviewUserPackages() {
  return useQuery({
    queryKey: ['overviewUserPackages'],
    queryFn: async () => {
      const result = await fetchAllPages((params) =>
        cdnApiClient.userPackageService.List(params),
      );
      const items = result.items;
      return {
        total: result.total,
        active: items.filter(
          (p) => p.package?.status === 'USER_PACKAGE_STATUS_ACTIVE',
        ).length,
        disabled: items.filter(
          (p) => p.package?.status === 'USER_PACKAGE_STATUS_DISABLED',
        ).length,
      };
    },
    retry: false,
    refetchOnWindowFocus: false,
  });
}
