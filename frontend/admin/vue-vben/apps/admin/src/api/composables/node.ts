import type {
  cdnservicev1_IssueInstallTokenResponse as CdnInstallResult,
  cdnservicev1_InstallToken as CdnInstallToken,
  cdnservicev1_Node as CdnNode,
  cdnservicev1_NodeIP as CdnNodeIP,
  cdnservicev1_NodeRelease as CdnNodeRelease,
} from '@cdn/api/cdn/admin';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

export type {
  CdnInstallResult,
  CdnInstallToken,
  CdnNode,
  CdnNodeIP,
  CdnNodeRelease,
};
export const nodeTypeOptions = computed(() =>
  ['L1', 'L2'].map((value) => ({ value: `NODE_TYPE_${value}`, label: value })),
);
export const nodeStatusOptions = computed(() =>
  ['PENDING_INIT', 'ENABLED', 'DISABLED', 'DELETING'].map((value) => ({
    value: `NODE_STATUS_${value}`,
    label: $t(`nodes.status${value}`),
  })),
);
export function nodeStatusName(value?: string) {
  return (
    nodeStatusOptions.value.find((item) => item.value === value)?.label ||
    $t('nodes.unknown')
  );
}
export function nodeStatusColor(value?: string) {
  return (
    (
      {
        NODE_STATUS_PENDING_INIT: 'orange',
        NODE_STATUS_ENABLED: 'green',
        NODE_STATUS_DISABLED: 'default',
        NODE_STATUS_DELETING: 'red',
      } as Record<string, string>
    )[value || ''] || 'default'
  );
}
export function fetchCdnNodes(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnNodes', query],
    queryFn: () => cdnApiClient.nodeService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnNode(id: string) {
  return cdnApiClient.nodeService.Get({ id });
}
export function fetchCdnInstallTokens(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['cdnInstallTokens', query],
    queryFn: () => cdnApiClient.installTokenService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchCdnNodeReleases() {
  return cdnApiClient.installTokenService.Releases({});
}
export function useUpdateCdnNode() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: {
      id: string;
      revision: string;
      values: Record<string, any>;
    }) =>
      cdnApiClient.nodeService.Update({
        id,
        revision,
        data: values as CdnNode,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}
export function useAddCdnNodeIPs() {
  return useMutation({
    mutationFn: ({
      nodeId,
      revision,
      ips,
    }: {
      ips: string[];
      nodeId: string;
      revision: string;
    }) => cdnApiClient.nodeService.AddIPs({ nodeId, revision, ips }),
  });
}
export function useUpdateCdnNodeIP() {
  return useMutation({
    mutationFn: ({
      nodeId,
      id,
      revision,
      values,
    }: {
      id: string;
      nodeId: string;
      revision: string;
      values: Record<string, any>;
    }) =>
      cdnApiClient.nodeService.UpdateIP({
        nodeId,
        id,
        revision,
        data: values as CdnNodeIP,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}
export function useDeleteCdnNodeIP() {
  return useMutation({
    mutationFn: ({
      nodeId,
      id,
      revision,
    }: {
      id: string;
      nodeId: string;
      revision: string;
    }) => cdnApiClient.nodeService.DeleteIP({ nodeId, id, revision }),
  });
}
// No query cache or persisted store may retain the one-time plaintext response.
export function useIssueCdnInstallToken() {
  return useMutation({
    gcTime: 0,
    mutationFn: ({
      areaId,
      releaseVersion,
    }: {
      areaId: string;
      releaseVersion: string;
    }) => cdnApiClient.installTokenService.Issue({ areaId, releaseVersion }),
  });
}
