import type {
  cdnservicev1_NodeAction as CdnNodeAction,
  cdnservicev1_ActionNodeRequest as CdnNodeActionRequest,
  cdnservicev1_NodeLifecycleOperation as CdnNodeLifecycleOperation,
} from '@cdn/api/cdn/admin';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { $t } from '#/locales';

import {
  nodeOperationNeedsRefresh,
  nodeOperationOptionalId,
} from './node-lifecycle-state';

export { nodeOperationIsCurrent } from './node-lifecycle-state';

export type { CdnNodeAction, CdnNodeActionRequest, CdnNodeLifecycleOperation };

export function useCdnNodeAction() {
  return useMutation({
    mutationFn: (request: CdnNodeActionRequest) =>
      cdnApiClient.nodeService.Action(request),
  });
}

export function useResumeCdnNodeOperation() {
  return useMutation({
    mutationFn: (request: { nodeId: string; operationId: string }) =>
      cdnApiClient.nodeService.Resume(request),
  });
}

export function useCdnNodeOperation(
  nodeId: Ref<string>,
  open: Ref<boolean>,
  expectedOperationId: Ref<string>,
) {
  return useQuery({
    queryKey: computed(() => [
      'cdnNodeOperation',
      nodeId.value,
      expectedOperationId.value,
    ]),
    queryFn: async ({ queryKey, signal }) => {
      // The generated transport has no cancellation parameter. Consuming the signal still
      // prevents detached/closed queries from accepting a late response into this observer.
      const result = await cdnApiClient.nodeService.GetOperation({
        nodeId: String(queryKey[1]),
      });
      if (signal.aborted) throw new Error('NODE_OPERATION_QUERY_CANCELLED');
      return result;
    },
    select: (data) => ({
      ...data,
      id: nodeOperationOptionalId(data.id),
      nodeId: nodeOperationOptionalId(data.nodeId),
      oldNodeId: nodeOperationOptionalId(data.oldNodeId),
      desiredVersion: nodeOperationOptionalId(data.desiredVersion),
      taskId: nodeOperationOptionalId(data.taskId),
    }),
    enabled: computed(() => open.value && !!nodeId.value),
    refetchInterval: (query) =>
      open.value &&
      nodeOperationNeedsRefresh(query.state.data, expectedOperationId.value)
        ? 2000
        : false,
    retry: false,
  });
}

export function nodeActionName(action?: string) {
  const suffix = action?.replace('NODE_ACTION_', '') ?? '';
  return ['DELETE', 'DISABLE', 'ENABLE', 'INITIALIZE', 'REPLACE'].includes(
    suffix,
  )
    ? $t(`lifecycle.action${suffix}`)
    : $t('nodes.unknown');
}

export function nodeOperationStatusColor(status?: string) {
  return (
    (
      { DONE: 'green', WAITING: 'orange', PENDING: 'blue' } as Record<
        string,
        string
      >
    )[status ?? ''] || 'default'
  );
}

export function nodeOperationStatusName(status?: string) {
  return ['DONE', 'PENDING', 'WAITING'].includes(status ?? '')
    ? $t(`lifecycle.status${status}`)
    : $t('nodes.unknown');
}

export function nodeOperationPhaseName(phase?: string) {
  // Safe fallback preserves new server phases without allowing missing translation keys to crash the page.
  const phases = [
    'PREPARE',
    'WITHDRAW_DNS',
    'SYNC_CONFIG',
    'ENSURE_KEY',
    'RESTORE_DNS',
    'REVOKE_KEYS',
    'DELETE_FINALIZE',
    'DONE',
  ];
  return phases.includes(phase ?? '')
    ? $t(`lifecycle.phase${phase}`)
    : phase || $t('nodes.unknown');
}
