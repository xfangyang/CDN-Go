import type {
  cdnservicev1_NodeMonitorMetricsRequest as NodeMonitorMetricsRequest,
  cdnservicev1_NodeMonitorMetricsResponse as NodeMonitorMetricsResponse,
  cdnservicev1_NodeMonitorRow as NodeMonitorRow,
} from '@cdn/api/cdn/admin';

import type { PaginationQuery } from '#/transport/rest';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';

export type {
  NodeMonitorMetricsRequest,
  NodeMonitorMetricsResponse,
  NodeMonitorRow,
};
export function fetchNodeMonitor(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['nodeMonitor', query.toRawParams()],
    queryFn: () => cdnApiClient.nodeMonitorService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function useNodeMonitorMetrics(
  request: Ref<NodeMonitorMetricsRequest>,
  enabled: Ref<boolean>,
) {
  return useQuery({
    queryKey: computed(() => ['nodeMonitorMetrics', request.value]),
    queryFn: () => cdnApiClient.nodeMonitorService.Metrics(request.value),
    enabled,
    staleTime: 0,
    retry: 0,
  });
}
export function monitorValue(
  value: number | string | undefined,
  divisor = 1,
  digits = 2,
) {
  if (value === undefined || value === null || value === '') return '—';
  if (
    typeof value === 'string' &&
    divisor === 1 &&
    digits === 0 &&
    /^\d+$/.test(value)
  )
    return BigInt(value).toLocaleString();
  const n = Number(value);
  if (!Number.isFinite(n)) return '—';
  const converted = n / divisor;
  if (converted !== 0 && Math.abs(converted) < 10 ** -digits)
    return converted.toLocaleString(undefined, { maximumSignificantDigits: 3 });
  return converted.toLocaleString(undefined, {
    maximumFractionDigits: digits,
  });
}
export function monitorPoints(
  rows: { time?: string; value?: number }[],
  gap = 60_000,
): [number, null | number][] {
  const result: [number, null | number][] = [];
  let previous: number | undefined;
  for (const row of rows) {
    const stamp = Date.parse(row.time ?? '');
    if (!Number.isFinite(stamp)) continue;
    if (previous !== undefined && stamp - previous > gap)
      result.push([previous + 1, null]);
    result.push([
      stamp,
      row.value !== undefined && Number.isFinite(row.value) ? row.value : null,
    ]);
    previous = stamp;
  }
  return result;
}
