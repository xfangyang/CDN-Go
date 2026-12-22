import type { LogFilter, LogKind } from '@cdn/api/logs';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useAccess } from '@vben/access';

import { collectLogFile, downloadsUnfinished, logQuery } from '@cdn/api/logs';
import { rangeQuery, rangeReady } from '@cdn/api/statistics';
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { PaginationQuery } from '#/transport/rest';

import { fetchCdnNodes } from './node';

// ---- M8 访问日志：管理端看全部用户，可按用户缩小 ----
export * from '@cdn/api/logs';

/** Whether log pages show and filter by account and node. */
export const logsByUser = true;

/** Where a ranking row's "view logs" leads. */
export const logPaths = {
  ACCESS: '/cdn/statistics/access-logs',
  STREAM: '/cdn/statistics/port-logs',
};

const logService = () => cdnApiClient.cdnAdminPortalService;

export function useCanDownloadLogs() {
  const access = useAccess();
  return computed(() => access.hasAccessByCodes(['cdn:access-log:download']));
}

export function useLogNodeOptions() {
  const nodes = useQuery({
    refetchOnWindowFocus: false,
    retry: false,
    queryKey: ['logNodeOptions'],
    queryFn: () => fetchCdnNodes(new PaginationQuery({ orderBy: ['id'] })),
  });
  return computed(() =>
    (nodes.data.value?.items ?? []).map((node) => ({
      label: node.name || `#${node.id}`,
      value: String(node.id),
    })),
  );
}

const logOptions = { refetchOnWindowFocus: false, retry: false } as const;

export function useSiteLogs(
  kind: LogKind,
  filter: Ref<LogFilter>,
  page: Ref<{ page: number; pageSize: number }>,
) {
  return useQuery({
    ...logOptions,
    queryKey: computed(() => ['siteLogs', kind, filter.value, page.value]),
    enabled: computed(() =>
      rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      logService().ListLogs({
        ...logQuery(kind, filter.value),
        ...page.value,
      } as any),
  });
}

export function useWafSummary(filter: Ref<LogFilter>) {
  return useQuery({
    ...logOptions,
    queryKey: computed(() => ['wafSummary', filter.value]),
    enabled: computed(() =>
      rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      logService().GetWafSummary({
        ...rangeQuery(filter.value.range, filter.value.custom),
        host: filter.value.host || undefined,
        userId: filter.value.userId || undefined,
      } as any),
    refetchInterval: 60_000,
  });
}

export function useLogDownloads(
  page: Ref<{ page: number; pageSize: number }>,
  active: Ref<boolean>,
) {
  return useQuery({
    ...logOptions,
    queryKey: computed(() => ['logDownloads', page.value]),
    enabled: computed(() => active.value),
    queryFn: () => logService().ListLogDownloads({ ...page.value }),
    // 生成中的记录每 3 秒看一次。
    refetchInterval: (query: any) =>
      downloadsUnfinished((query.state?.data ?? query)?.items) ? 3000 : false,
  });
}

export function useCreateLogDownload() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (request: { filter: LogFilter; kind: LogKind }) =>
      logService().CreateLogDownload(
        logQuery(request.kind, request.filter) as any,
      ),
    onSuccess: () => client.invalidateQueries({ queryKey: ['logDownloads'] }),
  });
}

export function fetchLogFile(id: string) {
  return collectLogFile((offset) =>
    logService().ReadLogDownload({ id, offset: String(offset) }),
  );
}
