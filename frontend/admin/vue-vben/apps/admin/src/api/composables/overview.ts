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
function metricPage() {
  return new PaginationQuery({ paging: { page: 1, pageSize: 200 } });
}

function toCount(total: string | undefined, fallback: number) {
  const value = Number(total ?? fallback);
  return Number.isFinite(value) ? value : fallback;
}

export function useOverviewNodes() {
  return useQuery({
    queryKey: ['overviewNodes'],
    queryFn: async () => {
      const result = await cdnApiClient.nodeService.List(
        metricPage().toRawParams(),
      );
      const items = result.items ?? [];
      return {
        total: toCount(result.total, items.length),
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
      const result = await cdnApiClient.siteService.List(
        metricPage().toRawParams(),
      );
      const items = result.items ?? [];
      return {
        total: toCount(result.total, items.length),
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
      const result = await cdnApiClient.certificateService.List(
        metricPage().toRawParams(),
      );
      const items = result.items ?? [];
      return {
        total: toCount(result.total, items.length),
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
      const result = await cdnApiClient.userPackageService.List(
        metricPage().toRawParams(),
      );
      const items = result.items ?? [];
      return {
        total: toCount(result.total, items.length),
        active: items.filter((p) => p.package?.status === 'USER_PACKAGE_STATUS_ACTIVE')
          .length,
        disabled: items.filter(
          (p) => p.package?.status === 'USER_PACKAGE_STATUS_DISABLED',
        ).length,
      };
    },
    retry: false,
    refetchOnWindowFocus: false,
  });
}
