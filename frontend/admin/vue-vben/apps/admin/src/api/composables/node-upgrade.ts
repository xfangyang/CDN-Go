import type { Ref } from 'vue';
import { computed } from 'vue';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

export function useCreateNodeUpgrade() {
  return useMutation({
    mutationFn: (input: {
      nodeIds: string[];
      requestId: string;
      version: string;
    }) => cdnApiClient.nodeUpgradeService.Create(input),
  });
}
export function useNodeUpgrade(
  id: Ref<string>,
  nodeId: Ref<string>,
  open: Ref<boolean>,
) {
  return useQuery({
    queryKey: computed(() => ['nodeUpgrade', id.value, nodeId.value]),
    queryFn: async () => {
      if (id.value)
        return cdnApiClient.nodeUpgradeService.Get({ id: id.value });
      const result = await cdnApiClient.nodeUpgradeService.List(
        new PaginationQuery({
          paging: { page: 1, pageSize: 20 },
          formValues: { node_id: nodeId.value },
          orderBy: ['-id'],
        }).toRawParams(),
      );
      return result.items?.[0] ?? null;
    },
    enabled: computed(() => open.value && !!(id.value || nodeId.value)),
    refetchInterval: computed(() => (open.value ? 2000 : false)),
    retry: false,
  });
}
const states = new Set([
  'CANCELLED',
  'FAILED',
  'HEALTHY',
  'OBSERVING',
  'PENDING',
  'QUEUED',
  'ROLLBACK_PENDING',
  'ROLLED_BACK',
  'RUNNING',
  'STOPPING',
  'SUCCEEDED',
  'UPGRADING',
]);
export function upgradeStatusName(status = 'PENDING') {
  return states.has(status) ? $t(`upgrade.status${status}`) : status;
}
export function upgradeStatusColor(status = '') {
  if (['FAILED', 'ROLLBACK_PENDING', 'STOPPING'].includes(status)) return 'red';
  if (['HEALTHY', 'SUCCEEDED'].includes(status)) return 'green';
  return ['CANCELLED', 'ROLLED_BACK'].includes(status) ? 'default' : 'blue';
}

export { type cdnservicev1_NodeUpgrade as NodeUpgrade } from '@cdn/api/cdn/admin';
