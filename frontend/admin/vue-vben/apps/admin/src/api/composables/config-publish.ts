import type { Ref } from 'vue';
import { computed } from 'vue';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { $t } from '#/locales';

export function useConfigPublication(nodeId: Ref<string>, open: Ref<boolean>) {
  return useQuery({
    queryKey: computed(() => ['configPublication', nodeId.value]),
    queryFn: () =>
      cdnApiClient.configPublishService.Get({ nodeId: nodeId.value }),
    // Proto JSON may omit zero-valued uint64 scalars. Keep their UI representation as decimal strings.
    select: (data) => ({
      ...data,
      desiredVersion: data.desiredVersion ?? '0',
      appliedVersion: data.appliedVersion ?? '0',
    }),
    enabled: computed(() => open.value && !!nodeId.value),
    refetchInterval: computed(() => (open.value ? 2000 : false)),
    retry: false,
  });
}
export function useRetryConfigPublication() {
  return useMutation({
    mutationFn: (nodeId: string) =>
      cdnApiClient.configPublishService.Retry({ nodeId }),
  });
}
export function publicationStatusName(status = 'SAVED') {
  const key = ['APPLYING', 'FAILED', 'PENDING', 'SAVED', 'SYNCED'].includes(
    status,
  )
    ? status
    : 'SAVED';
  return $t(`publish.status${key}`);
}
export function publicationStatusColor(status = 'SAVED') {
  return (
    (
      {
        SAVED: 'default',
        PENDING: 'blue',
        APPLYING: 'blue',
        FAILED: 'red',
        SYNCED: 'green',
      } as Record<string, string>
    )[status] || 'default'
  );
}
