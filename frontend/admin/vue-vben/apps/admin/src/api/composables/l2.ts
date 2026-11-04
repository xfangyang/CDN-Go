import type {
  cdnservicev1_L2Candidate as CdnL2Candidate,
  cdnservicev1_L2Condition as CdnL2Condition,
  cdnservicev1_L2Config as CdnL2Config,
  cdnservicev1_L2Configuration as CdnL2Configuration,
  cdnservicev1_L2MemberInput as CdnL2MemberInput,
} from '@cdn/api/cdn/admin';

import { computed } from 'vue';

import { $t } from '@vben/locales';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type {
  CdnL2Candidate,
  CdnL2Condition,
  CdnL2Config,
  CdnL2Configuration,
  CdnL2MemberInput,
};
export const l2ModeOptions = computed(() =>
  ['CACHE_ONLY', 'GLOBAL'].map((mode) => ({
    value: `L2_MODE_${mode}`,
    label: $t(`l2.mode${mode}`),
  })),
);
export const l2LoadMethodOptions = computed(() =>
  ['ROUND_ROBIN', 'URL_HASH'].map((method) => ({
    value: `L2_LOAD_METHOD_${method}`,
    label: $t(`l2.method${method}`),
  })),
);
export function l2ModeName(value: string) {
  return (
    l2ModeOptions.value.find((item) => item.value === value)?.label ?? value
  );
}
export function l2LoadMethodName(value: string) {
  return (
    l2LoadMethodOptions.value.find((item) => item.value === value)?.label ??
    value
  );
}
export function l2MemberKey(row: CdnL2MemberInput) {
  return `${row.nodeId}:${row.conditionId || '0'}`;
}
// R-L2-01/U-065: duplicate node+condition is invalid; the same node in multiple
// pools is allowed only when its weights agree. Always retain the full set.
export function validateL2Members(rows: CdnL2MemberInput[]) {
  const seen = new Set<string>();
  const weights = new Map<string, number>();
  return rows.map((row) => {
    const key = l2MemberKey(row);
    const weight = row.weight ?? 1;
    if (!row.nodeId || seen.has(key)) throw new Error('L2_MEMBER_DUPLICATE');
    if (!Number.isInteger(weight) || weight < 1 || weight > 100)
      throw new Error('L2_WEIGHT_INVALID');
    const previous = weights.get(row.nodeId);
    if (previous !== undefined && previous !== weight)
      throw new Error('L2_WEIGHT_CONFLICT');
    seen.add(key);
    weights.set(row.nodeId, weight);
    return { ...row, conditionId: row.conditionId || '0', weight };
  });
}
// Editing a node's weight changes every occurrence, preserving dedup semantics.
export function setL2NodeWeight(
  rows: CdnL2MemberInput[],
  nodeId: string,
  weight: number,
) {
  return validateL2Members(
    rows.map((row) =>
      row.nodeId === nodeId ? { ...row, weight } : { ...row },
    ),
  );
}
export function fetchL2Configs(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['l2Configs', query],
    queryFn: () => cdnApiClient.l2ConfigService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchL2Conditions(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['l2Conditions', query],
    queryFn: () => cdnApiClient.l2ConditionService.List(query.toRawParams()),
    staleTime: 0,
    retry: 0,
  });
}
export function fetchL2Config(id: string) {
  return cdnApiClient.l2ConfigService.Get({ id });
}
export function fetchL2Condition(id: string) {
  return cdnApiClient.l2ConditionService.Get({ id });
}
export function fetchL2Configuration(id: string) {
  return cdnApiClient.l2ConfigService.Configuration({ id });
}
async function writeL2<T>(call: () => Promise<T>) {
  try {
    return await call();
  } catch (error) {
    throw safeCdnRequestError(error);
  }
}
type Update = {
  id: string;
  revision: string;
  values: Record<string, unknown>;
};
type Delete = { id: string; revision: string };
export function useCreateL2Config() {
  return useMutation({
    mutationFn: (data: Partial<CdnL2Config>) =>
      writeL2(() =>
        cdnApiClient.l2ConfigService.Create({ data: data as CdnL2Config }),
      ),
  });
}
export function useUpdateL2Config() {
  return useMutation({
    mutationFn: ({ id, revision, values }: Update) =>
      writeL2(() =>
        cdnApiClient.l2ConfigService.Update({
          id,
          revision,
          data: values as CdnL2Config,
          updateMask: makeUpdateMask(Object.keys(values), false),
        }),
      ),
  });
}
export function useDeleteL2Config() {
  return useMutation({
    mutationFn: (request: Delete) =>
      writeL2(() => cdnApiClient.l2ConfigService.Delete(request)),
  });
}
export function useCreateL2Condition() {
  return useMutation({
    mutationFn: (data: Partial<CdnL2Condition>) =>
      writeL2(() =>
        cdnApiClient.l2ConditionService.Create({
          data: data as CdnL2Condition,
        }),
      ),
  });
}
export function useUpdateL2Condition() {
  return useMutation({
    mutationFn: ({ id, revision, values }: Update) =>
      writeL2(() =>
        cdnApiClient.l2ConditionService.Update({
          id,
          revision,
          data: values as CdnL2Condition,
          updateMask: makeUpdateMask(Object.keys(values), false),
        }),
      ),
  });
}
export function useDeleteL2Condition() {
  return useMutation({
    mutationFn: (request: Delete) =>
      writeL2(() => cdnApiClient.l2ConditionService.Delete(request)),
  });
}
export function useSaveL2Members() {
  return useMutation({
    mutationFn: (request: { members: CdnL2MemberInput[] } & Delete) =>
      writeL2(() =>
        cdnApiClient.l2ConfigService.SaveMembers({
          ...request,
          members: validateL2Members(request.members),
        }),
      ),
  });
}
