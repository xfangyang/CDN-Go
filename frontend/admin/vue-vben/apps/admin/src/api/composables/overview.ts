import type { OverviewDimension, OverviewRange } from '@cdn/api/overview';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useUserStore } from '@vben/stores';

import { useQuery, useQueryClient } from '@tanstack/vue-query';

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

// ---- M8-06 服务概览：网络、排行、账号与系统状态 ----
export * from '@cdn/api/overview';

export function useOverviewNetwork(
  range: Ref<OverviewRange>,
  custom: Ref<{ from: string; to: string } | undefined>,
) {
  return useQuery({
    queryKey: computed(() => [
      'overviewNetwork',
      range.value,
      range.value === 'CUSTOM' ? custom.value : undefined,
    ]),
    enabled: computed(() => range.value !== 'CUSTOM' || !!custom.value),
    queryFn: () =>
      cdnApiClient.cdnAdminPortalService.GetNetwork({
        from: range.value === 'CUSTOM' ? custom.value?.from : undefined,
        range: range.value,
        to: range.value === 'CUSTOM' ? custom.value?.to : undefined,
      }),
    refetchInterval: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useOverviewTop(dimension: Ref<OverviewDimension>) {
  return useQuery({
    queryKey: computed(() => ['overviewTop', dimension.value]),
    queryFn: () =>
      cdnApiClient.cdnAdminPortalService.GetTop({
        dimension: dimension.value,
      }),
    refetchInterval: 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useOverviewSummary() {
  const user = useUserStore();
  return useQuery({
    queryKey: computed(() => ['overviewSummary', user.userInfo?.id]),
    queryFn: () => cdnApiClient.cdnAdminPortalService.GetSummary({}),
    refetchInterval: 30_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useOverviewOperations(range: Ref<string>) {
  return useQuery({
    queryKey: computed(() => ['overviewOperations', range.value]),
    queryFn: () =>
      cdnApiClient.cdnAdminPortalService.GetOperations({ range: range.value }),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** “刷新”按钮：让图表和排行一起重新读取。 */
export function useRefreshOverviewFigures() {
  const client = useQueryClient();
  const keys = new Set([
    'overviewNetwork',
    'overviewOperations',
    'overviewTop',
  ]);
  return () =>
    client.invalidateQueries({
      predicate: (query) => keys.has(String(query.queryKey[0])),
    });
}
