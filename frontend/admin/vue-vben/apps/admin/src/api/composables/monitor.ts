import type {
  cdnservicev1_MonitorBandwidth as CdnMonitorBandwidth,
  cdnservicev1_MonitorGroup as CdnMonitorGroup,
  cdnservicev1_MonitorInstallation as CdnMonitorInstallation,
  cdnservicev1_MonitorNotificationRule as CdnMonitorNotificationRule,
  cdnservicev1_MonitorPoint as CdnMonitorPoint,
  cdnservicev1_MonitorPolicy as CdnMonitorPolicy,
  cdnservicev1_MonitorSettings as CdnMonitorSettings,
  cdnservicev1_MonitorSwitchLog as CdnMonitorSwitchLog,
  cdnservicev1_MonitorTarget as CdnMonitorTarget,
  cdnservicev1_DeleteMonitorGroupRequest,
  cdnservicev1_DeleteMonitorPointRequest,
  cdnservicev1_DeleteMonitorPolicyRequest,
  cdnservicev1_IssueMonitorInstallationRequest,
  cdnservicev1_UpdateMonitorBandwidthRequest,
  cdnservicev1_UpdateMonitorGroupRequest,
  cdnservicev1_UpdateMonitorPointRequest,
  cdnservicev1_UpdateMonitorPolicyRequest,
  cdnservicev1_UpdateMonitorSettingsRequest,
} from '@cdn/api/cdn/admin';

import { computed, type Ref } from 'vue';

import { i18n } from '@vben/locales';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type {
  CdnMonitorBandwidth,
  CdnMonitorGroup,
  CdnMonitorInstallation,
  CdnMonitorNotificationRule,
  CdnMonitorPoint,
  CdnMonitorPolicy,
  CdnMonitorSettings,
  CdnMonitorSwitchLog,
  CdnMonitorTarget,
};
export const monitorScopes = ['GLOBAL', 'AREA', 'NODE', 'IP'] as const;
export const monitorProtocols = ['HTTP', 'HTTPS', 'TCP', 'PING'] as const;
export const monitorActions = ['NONE', 'PAUSE'] as const;
export const monitorNotificationEvents = [
  'FAILED',
  'RECOVERED',
  'BANDWIDTH',
] as const;

export function monitorConfigured(value: unknown): boolean {
  return value !== undefined && value !== null && value !== '';
}
export function monitorBooleanFormValue(value?: boolean) {
  if (value === undefined) return undefined;
  return value ? 'ENABLED' : 'DISABLED';
}
export function monitorBooleanFromForm(value: unknown): boolean | undefined {
  if (typeof value === 'boolean') return value;
  if (value === 'ENABLED') return true;
  if (value === 'DISABLED') return false;
  return undefined;
}
export function monitorBooleanName(value?: boolean, fact = false) {
  if (value === undefined) return i18n.global.t('monitor.unconfigured');
  if (fact) return i18n.global.t(value ? 'monitor.yes' : 'monitor.no');
  return i18n.global.t(value ? 'monitor.enabled' : 'monitor.disabled');
}
export function monitorBooleanColor(value?: boolean) {
  if (value === undefined) return 'orange';
  return value ? 'green' : 'default';
}
export function monitorStateName(value?: string) {
  const known = [
    'UNCONFIGURED',
    'WAITING',
    'INSUFFICIENT_POINTS',
    'JUDGED_FAILED',
    'HEALTHY',
    'DISABLED',
    'INVALID_SAMPLE',
    'DUPLICATE',
    'CONFLICT',
    'LATE',
    'EXCEEDED',
    'RECOVERED',
  ];
  return value && known.includes(value)
    ? i18n.global.t(`monitor.states.${value}`)
    : value || i18n.global.t('monitor.unconfigured');
}
export function monitorStateColor(value?: string) {
  if (value === 'HEALTHY') return 'green';
  if (value === 'JUDGED_FAILED') return 'red';
  return 'orange';
}
export function monitorDNSStatusName(value?: string) {
  const known = [
    'WAITING',
    'PENDING',
    'VERIFIED',
    'NO_DNS_MEMBERSHIP',
    'NO_DNS_TARGET',
    'OBSERVED',
  ];
  return value && known.includes(value)
    ? i18n.global.t(`monitor.dnsStates.${value}`)
    : value || i18n.global.t('monitor.unconfigured');
}
export function monitorEventName(value?: string) {
  const known = [
    ...monitorNotificationEvents,
    'BANDWIDTH_RECOVERED',
    'CONFIGURATION_WITHDRAWN',
    'BANDWIDTH_WITHDRAWN',
    'RECONCILE',
  ];
  return value && known.includes(value)
    ? i18n.global.t(`monitor.events.${value}`)
    : value || i18n.global.t('monitor.unconfigured');
}
export function monitorNotificationEventName(value?: string) {
  return monitorNotificationEvents.includes(value as never)
    ? i18n.global.t(`monitor.notificationEvents.${value}`)
    : value || i18n.global.t('monitor.unconfigured');
}
export function monitorReasons(values?: string[]) {
  return (
    (values || [])
      .map((value) =>
        ['AVAILABILITY', 'BANDWIDTH'].includes(value)
          ? i18n.global.t(`monitor.reasons.${value}`)
          : value,
      )
      .join(', ') || i18n.global.t('monitor.noReasons')
  );
}
export function monitorScopeName(value?: string) {
  return monitorScopes.includes(value as never)
    ? i18n.global.t(`monitor.scopes.${value}`)
    : i18n.global.t('monitor.unconfigured');
}
// U-063: missing values stay missing; false/zero are explicit configurations.
export function monitorValueName(value: unknown) {
  return monitorConfigured(value)
    ? String(value)
    : i18n.global.t('monitor.unconfigured');
}
export function monitorChangedFields(
  original: Record<string, unknown> | undefined,
  values: Record<string, unknown>,
) {
  return Object.fromEntries(
    Object.entries(values).filter(([key, value]) => {
      if (!original) return value !== undefined;
      return JSON.stringify(value) !== JSON.stringify(original[key]);
    }),
  );
}

// U-063: only irrelevant protocol/scope fields are cleared. Probe values stay explicit.
export function monitorResourceValues(
  kind: 'groups' | 'points' | 'policies',
  values: Record<string, unknown>,
): Record<string, unknown> {
  if (kind === 'groups')
    return {
      name: values.name,
      minimumValidPoints: values.minimumValidPoints,
      failureRatio: values.failureRatio,
    };
  if (kind === 'points')
    return {
      name: values.name,
      regionLabel: values.regionLabel || '',
      enabled: monitorBooleanFromForm(values.enabled),
      groupIds: values.groupIds || [],
      heartbeatIntervalSeconds: values.heartbeatIntervalSeconds,
      pollIntervalSeconds: values.pollIntervalSeconds,
      requestTimeoutMs: values.requestTimeoutMs,
      concurrency: values.concurrency,
    };
  const isHttp = ['HTTP', 'HTTPS'].includes(String(values.protocol));
  return {
    name: values.name,
    scope: values.scope,
    areaId: values.scope === 'AREA' ? values.areaId : '0',
    nodeId: ['IP', 'NODE'].includes(String(values.scope)) ? values.nodeId : '0',
    nodeIpId: values.scope === 'IP' ? values.nodeIpId : '0',
    enabled: monitorBooleanFromForm(values.enabled),
    protocol: values.protocol,
    port: values.protocol === 'PING' ? 0 : values.port,
    path: isHttp ? values.path : '',
    host: isHttp ? values.host || '' : '',
    expectedStatus: isHttp ? values.expectedStatus : 0,
    timeoutMs: values.timeoutMs,
    intervalSeconds: values.intervalSeconds,
    consecutiveThreshold: values.consecutiveThreshold,
    action: values.action,
    groupIds: values.groupIds || [],
  };
}

function listMonitor<T>(
  key: string,
  query: PaginationQuery,
  call: () => Promise<T>,
) {
  return queryClient.fetchQuery({
    queryKey: [key, query],
    queryFn: async () => {
      try {
        return await call();
      } catch (error) {
        throw safeCdnRequestError(error);
      }
    },
    retry: 0,
    staleTime: 0,
  });
}
function useMonitorMutation<T, R>(
  call: (input: T) => Promise<R>,
  privateResult = false,
) {
  return useMutation({
    gcTime: privateResult ? 0 : undefined,
    mutationFn: async (input: T) => {
      try {
        return await call(input);
      } catch (error) {
        throw safeCdnRequestError(error);
      }
    },
  });
}
export function fetchMonitorPoints(query: PaginationQuery) {
  return listMonitor('monitorPoints', query, () =>
    cdnApiClient.monitorPointService.List(query.toRawParams()),
  );
}
export function fetchMonitorPoint(id: string) {
  return cdnApiClient.monitorPointService.Get({ id });
}
export function useCreateMonitorPoint() {
  return useMonitorMutation((data: Partial<CdnMonitorPoint>) =>
    cdnApiClient.monitorPointService.Create({ data: data as CdnMonitorPoint }),
  );
}
export function useUpdateMonitorPoint() {
  return useMonitorMutation((input: cdnservicev1_UpdateMonitorPointRequest) =>
    cdnApiClient.monitorPointService.Update(input),
  );
}
export function useDeleteMonitorPoint() {
  return useMonitorMutation((input: cdnservicev1_DeleteMonitorPointRequest) =>
    cdnApiClient.monitorPointService.Delete(input),
  );
}
export async function fetchMonitorInstallation(id: string) {
  // Never put a one-time installation response into the shared query cache.
  const result = await cdnApiClient.monitorPointService.PreviewInstallation({
    id,
  });
  return { ...result, installToken: undefined, expiresAt: undefined };
}
export function useIssueMonitorInstallation() {
  return useMonitorMutation(
    (input: cdnservicev1_IssueMonitorInstallationRequest) =>
      cdnApiClient.monitorPointService.Installation(input),
    true,
  );
}
export function fetchMonitorGroups(query: PaginationQuery) {
  return listMonitor('monitorGroups', query, () =>
    cdnApiClient.monitorGroupService.List(query.toRawParams()),
  );
}
export function fetchMonitorGroup(id: string) {
  return cdnApiClient.monitorGroupService.Get({ id });
}
export function useCreateMonitorGroup() {
  return useMonitorMutation((data: Partial<CdnMonitorGroup>) =>
    cdnApiClient.monitorGroupService.Create({ data: data as CdnMonitorGroup }),
  );
}
export function useUpdateMonitorGroup() {
  return useMonitorMutation((input: cdnservicev1_UpdateMonitorGroupRequest) =>
    cdnApiClient.monitorGroupService.Update(input),
  );
}
export function useDeleteMonitorGroup() {
  return useMonitorMutation((input: cdnservicev1_DeleteMonitorGroupRequest) =>
    cdnApiClient.monitorGroupService.Delete(input),
  );
}
export function fetchMonitorPolicies(query: PaginationQuery) {
  return listMonitor('monitorPolicies', query, () =>
    cdnApiClient.monitorPolicyService.List(query.toRawParams()),
  );
}
export function fetchMonitorPolicy(id: string) {
  return cdnApiClient.monitorPolicyService.Get({ id });
}
export function useCreateMonitorPolicy() {
  return useMonitorMutation((data: Partial<CdnMonitorPolicy>) =>
    cdnApiClient.monitorPolicyService.Create({
      data: data as CdnMonitorPolicy,
    }),
  );
}
export function useUpdateMonitorPolicy() {
  return useMonitorMutation((input: cdnservicev1_UpdateMonitorPolicyRequest) =>
    cdnApiClient.monitorPolicyService.Update(input),
  );
}
export function useDeleteMonitorPolicy() {
  return useMonitorMutation((input: cdnservicev1_DeleteMonitorPolicyRequest) =>
    cdnApiClient.monitorPolicyService.Delete(input),
  );
}
export function fetchMonitorTargets(query: PaginationQuery) {
  return listMonitor('monitorTargets', query, () =>
    cdnApiClient.monitorTargetService.List(query.toRawParams()),
  );
}
export function fetchMonitorTarget(id: string) {
  return cdnApiClient.monitorTargetService.Get({ id });
}
export function fetchMonitorSwitchLogs(query: PaginationQuery) {
  return listMonitor('monitorSwitchLogs', query, () =>
    cdnApiClient.monitorSwitchLogService.List(query.toRawParams()),
  );
}
export function fetchMonitorSwitchLog(id: string) {
  return cdnApiClient.monitorSwitchLogService.Get({ id });
}
export async function fetchMonitorSettings() {
  const result = await cdnApiClient.monitorSettingsService.Get({});
  return { ...result, revision: result.revision ?? '0' };
}
export function useMonitorSettings() {
  return useQuery({
    queryKey: ['monitorSettings'],
    queryFn: fetchMonitorSettings,
    retry: 0,
    staleTime: 0,
  });
}
export function useUpdateMonitorSettings() {
  return useMonitorMutation(
    (input: cdnservicev1_UpdateMonitorSettingsRequest) =>
      cdnApiClient.monitorSettingsService.Update(input),
  );
}
export async function fetchMonitorBandwidth(nodeId: string) {
  const result = await cdnApiClient.monitorBandwidthService.Get({ nodeId });
  return { ...result, revision: result.revision ?? '0' };
}
export function useMonitorBandwidth(nodeId: Ref<string>) {
  return useQuery({
    queryKey: computed(() => ['monitorBandwidth', nodeId.value]),
    enabled: computed(() => !!nodeId.value),
    queryFn: () => fetchMonitorBandwidth(nodeId.value),
    retry: 0,
    staleTime: 0,
  });
}
export function useUpdateMonitorBandwidth() {
  return useMonitorMutation(
    (input: cdnservicev1_UpdateMonitorBandwidthRequest) =>
      cdnApiClient.monitorBandwidthService.Update(input),
  );
}
