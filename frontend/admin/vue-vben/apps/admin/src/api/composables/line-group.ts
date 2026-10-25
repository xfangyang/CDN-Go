import type {
  cdnservicev1_LineCandidateIP as CdnLineCandidateIP,
  cdnservicev1_LineConfiguration as CdnLineConfiguration,
  cdnservicev1_LineGroup as CdnLineGroup,
  cdnservicev1_LineMember as CdnLineMember,
  cdnservicev1_LineMemberInput as CdnLineMemberInput,
  cdnservicev1_LineValidationStatus,
} from '@cdn/api/cdn/admin';

import { i18n } from '@vben/locales';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type {
  CdnLineCandidateIP,
  CdnLineConfiguration,
  CdnLineGroup,
  CdnLineMember,
  CdnLineMemberInput,
};

export function lineMemberKey(row: CdnLineMemberInput) {
  return `${row.dnsLine}:${row.nodeId}:${row.nodeIpId || '0'}`;
}
export function lineIPKey(
  row: Pick<CdnLineMemberInput, 'nodeId' | 'nodeIpId'>,
) {
  return `${row.nodeId}:${row.nodeIpId || '0'}`;
}
export function lineValidationName(status?: cdnservicev1_LineValidationStatus) {
  if (status === 'LINE_VALIDATION_STATUS_VERIFIED')
    return i18n.global.t('lines.verified');
  if (status === 'LINE_VALIDATION_STATUS_REJECTED')
    return i18n.global.t('lines.rejected');
  return i18n.global.t('lines.pending');
}
export function lineMemberStats(row: CdnLineGroup) {
  return (row.memberStats || [])
    .map((s) =>
      i18n.global.t('lines.stats', {
        line: s.dnsLine,
        primary: s.primary || '0',
        backup: s.backup || '0',
      }),
    )
    .join('; ');
}
// Preserve bigint IDs and the full per-line set, including unchanged frozen rows. / U-061。
export function patchLineMembers(
  rows: CdnLineMemberInput[],
  keys: Set<string>,
  patch: null | Partial<CdnLineMemberInput>,
  frozen: Set<string>,
) {
  if (
    rows.some(
      (row) => keys.has(lineMemberKey(row)) && frozen.has(lineIPKey(row)),
    )
  )
    throw new Error('LINE_MEMBER_FROZEN');
  return rows.flatMap((row) => {
    if (!keys.has(lineMemberKey(row))) return [{ ...row }];
    if (patch) return [{ ...row, ...patch }];
    return [];
  });
}
export function fetchLineGroups(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['lineGroups', query],
    retry: 0,
    staleTime: 0,
    queryFn: () => cdnApiClient.lineGroupService.List(query.toRawParams()),
  });
}
export function fetchLineGroup(id: string) {
  return cdnApiClient.lineGroupService.Get({ id });
}
export function fetchLineConfiguration(id: string) {
  return cdnApiClient.lineGroupService.Configuration({ id });
}
async function writeLine<T>(call: () => Promise<T>): Promise<T> {
  try {
    return await call();
  } catch (error) {
    throw safeCdnRequestError(error);
  }
}
export function useCreateLineGroup() {
  return useMutation({
    mutationFn: (values: Partial<CdnLineGroup>) =>
      writeLine(() =>
        cdnApiClient.lineGroupService.Create({ data: values as CdnLineGroup }),
      ),
  });
}
export function useUpdateLineGroup() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: {
      id: string;
      revision: string;
      values: Record<string, unknown>;
    }) =>
      writeLine(() =>
        cdnApiClient.lineGroupService.Update({
          id,
          revision,
          data: values as CdnLineGroup,
          updateMask: makeUpdateMask(Object.keys(values), false),
        }),
      ),
  });
}
export function useDeleteLineGroup() {
  return useMutation({
    mutationFn: ({ id, revision }: { id: string; revision: string }) =>
      writeLine(() => cdnApiClient.lineGroupService.Delete({ id, revision })),
  });
}
export function useSaveLineMembers() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      members,
    }: {
      id: string;
      members: CdnLineMemberInput[];
      revision: string;
    }) =>
      writeLine(() =>
        cdnApiClient.lineGroupService.SaveMembers({ id, revision, members }),
      ),
  });
}
