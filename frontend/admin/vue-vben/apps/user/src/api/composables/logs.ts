import type { LogFilter, LogKind } from '@cdn/api/logs';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { collectLogFile, downloadsUnfinished, logQuery } from '@cdn/api/logs';
import { rangeQuery, rangeReady } from '@cdn/api/statistics';
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';

// ---- M8 访问日志：只含本人数据 ----
export * from '@cdn/api/logs';

/** Whether log pages show and filter by account and node. */
export const logsByUser = false;

/** Where a ranking row's "view logs" leads. */
export const logPaths = {
  ACCESS: '/statistics/access-logs',
  STREAM: '/statistics/port-logs',
};

const logService = () => userApi.userPortalService;

export function useCanDownloadLogs() {
  return computed(() => true);
}

/** Nodes are not shown to customers. / §9.1 */
export function useLogNodeOptions() {
  return computed<{ label: string; value: string }[]>(() => []);
}

const logOptions = { refetchOnWindowFocus: false, retry: false } as const;

export function useSiteLogs(
  kind: LogKind,
  filter: Ref<LogFilter>,
  page: Ref<{ page: number; pageSize: number }>,
) {
  const auth = useUserAuth();
  return useQuery({
    ...logOptions,
    queryKey: computed(() => [
      'siteLogs',
      auth.sessionVersion,
      kind,
      filter.value,
      page.value,
    ]),
    enabled: computed(
      () => !!auth.token && rangeReady(filter.value.range, filter.value.custom),
    ),
    queryFn: () =>
      logService().ListLogs({
        ...logQuery(kind, filter.value),
        ...page.value,
      } as any),
  });
}

export function useWafSummary(filter: Ref<LogFilter>) {
  const auth = useUserAuth();
  return useQuery({
    ...logOptions,
    queryKey: computed(() => ['wafSummary', auth.sessionVersion, filter.value]),
    enabled: computed(
      () => !!auth.token && rangeReady(filter.value.range, filter.value.custom),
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
  const auth = useUserAuth();
  return useQuery({
    ...logOptions,
    queryKey: computed(() => ['logDownloads', auth.sessionVersion, page.value]),
    enabled: computed(() => !!auth.token && active.value),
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
