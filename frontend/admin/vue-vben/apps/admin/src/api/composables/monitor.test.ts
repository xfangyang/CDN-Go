import type {
  CdnMonitorBandwidth,
  CdnMonitorPoint,
  CdnMonitorSettings,
} from './monitor';

import { createApp, effectScope, nextTick, ref } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { makeUpdateMask } from '#/transport/rest';
import { PaginationQuery } from '#/transport/rest/pagination';

import {
  fetchMonitorBandwidth,
  fetchMonitorGroups,
  fetchMonitorInstallation,
  fetchMonitorPoints,
  fetchMonitorPolicies,
  fetchMonitorSettings,
  fetchMonitorSwitchLogs,
  fetchMonitorTargets,
  monitorBooleanFormValue,
  monitorBooleanFromForm,
  monitorBooleanName,
  monitorChangedFields,
  monitorConfigured,
  monitorDNSStatusName,
  monitorEventName,
  monitorNotificationEventName,
  monitorReasons,
  monitorResourceValues,
  monitorStateName,
  monitorValueName,
  useDeleteMonitorPoint,
  useIssueMonitorInstallation,
  useMonitorBandwidth,
  useUpdateMonitorBandwidth,
  useUpdateMonitorPoint,
  useUpdateMonitorSettings,
} from './monitor';

const services = vi.hoisted(() => {
  const service = () => ({
    List: vi.fn(),
    Get: vi.fn(),
    Create: vi.fn(),
    Update: vi.fn(),
    Delete: vi.fn(),
    PreviewInstallation: vi.fn(),
    Installation: vi.fn(),
  });
  return {
    monitorPointService: service(),
    monitorGroupService: service(),
    monitorPolicyService: service(),
    monitorTargetService: service(),
    monitorSwitchLogService: service(),
    monitorSettingsService: service(),
    monitorBandwidthService: service(),
  };
});
vi.mock('#/api/cdn-client', () => ({ cdnApiClient: services }));
vi.mock('@vben/locales', () => ({
  i18n: { global: { t: (key: string) => key } },
}));
vi.mock('#/plugins/vue-query', () => ({ queryClient: new QueryClient() }));

function context<T>(run: () => T) {
  const client = new QueryClient();
  const app = createApp({});
  app.use(VueQueryPlugin, { queryClient: client });
  const scope = effectScope();
  const result = app.runWithContext(() => scope.run(run));
  if (!result) throw new Error('M405 fixture scope unavailable');
  return {
    result,
    client,
    stop() {
      scope.stop();
      client.clear();
    },
  };
}

beforeEach(() => vi.clearAllMocks());

describe('m4-05 U-063 / R-MON-01..06 monitoring management', () => {
  it('keeps unset configuration distinct from explicit false and zero without inventing probe defaults', () => {
    for (const value of [undefined, null, ''])
      expect(monitorConfigured(value)).toBe(false);
    for (const value of [false, 0, '0'])
      expect(monitorConfigured(value)).toBe(true);
    expect(monitorBooleanName()).toBe('monitor.unconfigured');
    expect(monitorBooleanName(false)).toBe('monitor.disabled');
    expect(monitorBooleanName(false, true)).toBe('monitor.no');
    expect(monitorBooleanFormValue(false)).toBe('DISABLED');
    expect(monitorBooleanFormValue()).toBeUndefined();
    expect(monitorBooleanFromForm('DISABLED')).toBe(false);
    expect(monitorBooleanFromForm(undefined)).toBeUndefined();
    expect(
      monitorResourceValues('points', { enabled: 'DISABLED' }).enabled,
    ).toBe(false);
    expect(monitorValueName(undefined)).toBe('monitor.unconfigured');
    expect(monitorValueName(0)).toBe('0');
    const point = monitorResourceValues('points', { name: 'FAKE M405 point' });
    expect(point.enabled).toBeUndefined();
    expect(point.heartbeatIntervalSeconds).toBeUndefined();
    expect(point.pollIntervalSeconds).toBeUndefined();
    expect(point.requestTimeoutMs).toBeUndefined();
    expect(point.concurrency).toBeUndefined();
    expect(point.groupIds).toEqual([]);
    const policy = monitorResourceValues('policies', {});
    for (const field of [
      'protocol',
      'enabled',
      'timeoutMs',
      'intervalSeconds',
      'consecutiveThreshold',
      'action',
    ])
      expect(policy[field]).toBeUndefined();
  });
  it('clears irrelevant scope/protocol fields and preserves explicit main-IP and empty group selection', () => {
    const input = {
      scope: 'IP',
      nodeId: '9007199254740993',
      nodeIpId: '0',
      areaId: '9007199254740995',
      protocol: 'PING',
      port: 443,
      path: '/health',
      host: 'fake.example.test',
      expectedStatus: 204,
      enabled: false,
      groupIds: [],
    };
    expect(monitorResourceValues('policies', input)).toMatchObject({
      nodeId: '9007199254740993',
      nodeIpId: '0',
      areaId: '0',
      port: 0,
      path: '',
      host: '',
      expectedStatus: 0,
      enabled: false,
      groupIds: [],
    });
    expect(
      monitorResourceValues('policies', {
        ...input,
        scope: 'GLOBAL',
        protocol: 'TCP',
        port: 9443,
      }),
    ).toMatchObject({
      nodeId: '0',
      nodeIpId: '0',
      areaId: '0',
      port: 9443,
      path: '',
      expectedStatus: 0,
    });
    expect(
      monitorResourceValues('policies', {
        ...input,
        scope: 'AREA',
        protocol: 'HTTPS',
        host: '',
      }),
    ).toMatchObject({
      areaId: '9007199254740995',
      nodeId: '0',
      port: 443,
      path: '/health',
      host: '',
      expectedStatus: 204,
    });
  });
  it('only masks changed fields, including explicit optional threshold removal', () => {
    const patch = monitorChangedFields(
      { name: 'same', enabled: true, groupIds: ['3'], consecutiveThreshold: 4 },
      {
        name: 'same',
        enabled: false,
        groupIds: [],
        consecutiveThreshold: undefined,
      },
    );
    expect(patch).toEqual({
      enabled: false,
      groupIds: [],
      consecutiveThreshold: undefined,
    });
    expect(makeUpdateMask(Object.keys(patch), false)).toBe(
      'enabled,groupIds,consecutiveThreshold',
    );
    expect(
      monitorChangedFields(undefined, { enabled: undefined, failureRatio: 0 }),
    ).toEqual({ failureRatio: 0 });
  });
  it('displays insufficient/unconfigured results and both pause reasons without implying applied DNS', () => {
    expect(monitorStateName('INSUFFICIENT_POINTS')).toBe(
      'monitor.states.INSUFFICIENT_POINTS',
    );
    expect(monitorStateName()).toBe('monitor.unconfigured');
    expect(monitorDNSStatusName('NO_DNS_MEMBERSHIP')).toBe(
      'monitor.dnsStates.NO_DNS_MEMBERSHIP',
    );
    expect(monitorDNSStatusName('VERIFIED')).toBe('monitor.dnsStates.VERIFIED');
    expect(monitorStateName('FUTURE_STATE')).toBe('FUTURE_STATE');
    expect(monitorStateName('LATE')).toBe('monitor.states.LATE');
    expect(monitorReasons(['AVAILABILITY', 'BANDWIDTH'])).toBe(
      'monitor.reasons.AVAILABILITY, monitor.reasons.BANDWIDTH',
    );
    expect(monitorReasons([])).toBe('monitor.noReasons');
    expect(monitorDNSStatusName('OBSERVED')).toBe('monitor.dnsStates.OBSERVED');
    for (const event of [
      'FAILED',
      'RECOVERED',
      'BANDWIDTH_RECOVERED',
      'CONFIGURATION_WITHDRAWN',
      'BANDWIDTH_WITHDRAWN',
      'RECONCILE',
    ])
      expect(monitorEventName(event)).toBe(`monitor.events.${event}`);
    expect(monitorEventName('FUTURE_EVENT')).toBe('FUTURE_EVENT');
    expect(monitorNotificationEventName('RECOVERED')).toBe(
      'monitor.notificationEvents.RECOVERED',
    );
  });
  it('uses generated read clients and exact string ID filters for every list', async () => {
    const lists = [
      [services.monitorPointService, fetchMonitorPoints],
      [services.monitorGroupService, fetchMonitorGroups],
      [services.monitorPolicyService, fetchMonitorPolicies],
      [services.monitorTargetService, fetchMonitorTargets],
      [services.monitorSwitchLogService, fetchMonitorSwitchLogs],
    ] as const;
    for (const [service, fetch] of lists) {
      service.List.mockResolvedValue({ items: [], total: '0' });
      await fetch(
        new PaginationQuery({
          formValues: { id: '9007199254740993' },
          orderBy: ['id'],
        }),
      );
      expect(JSON.parse(service.List.mock.calls[0]?.[0].query)).toEqual({
        id: '9007199254740993',
      });
      expect(service.Create).not.toHaveBeenCalled();
      expect(service.Delete).not.toHaveBeenCalled();
    }
  });
  it('passes original revision and FieldMask for writes, keeping node bandwidth separate from IP policy', async () => {
    const ctx = context(() => ({
      point: useUpdateMonitorPoint(),
      remove: useDeleteMonitorPoint(),
      settings: useUpdateMonitorSettings(),
      bandwidth: useUpdateMonitorBandwidth(),
    }));
    try {
      await ctx.result.point.mutateAsync({
        id: '9007199254740993',
        revision: '9007199254740995',
        data: { enabled: false } as CdnMonitorPoint,
        updateMask: 'enabled',
      });
      expect(services.monitorPointService.Update).toHaveBeenCalledWith({
        id: '9007199254740993',
        revision: '9007199254740995',
        data: { enabled: false },
        updateMask: 'enabled',
      });
      await ctx.result.remove.mutateAsync({
        id: '9007199254740993',
        revision: '9007199254740995',
      });
      expect(services.monitorPointService.Delete).toHaveBeenCalledWith({
        id: '9007199254740993',
        revision: '9007199254740995',
      });
      await ctx.result.settings.mutateAsync({
        revision: '7',
        data: { dnsAutoSwitchEnabled: false } as CdnMonitorSettings,
        updateMask: 'dnsAutoSwitchEnabled',
      });
      expect(services.monitorSettingsService.Update).toHaveBeenCalledWith({
        revision: '7',
        data: { dnsAutoSwitchEnabled: false },
        updateMask: 'dnsAutoSwitchEnabled',
      });
      await ctx.result.bandwidth.mutateAsync({
        nodeId: '9007199254740993',
        revision: '9',
        data: { consecutiveThreshold: undefined } as CdnMonitorBandwidth,
        updateMask: 'consecutiveThreshold',
      });
      expect(
        services.monitorBandwidthService.Update.mock.calls[0]?.[0],
      ).toMatchObject({
        nodeId: '9007199254740993',
        revision: '9',
        updateMask: 'consecutiveThreshold',
      });
      expect(services.monitorPolicyService.Update).not.toHaveBeenCalled();
    } finally {
      ctx.stop();
    }
  });
  it('uses the protobuf zero revision for first-time configuration without filling optional policy values', async () => {
    services.monitorSettingsService.Get.mockResolvedValue({
      notifications: [],
    });
    services.monitorBandwidthService.Get.mockResolvedValue({
      nodeId: '9007199254740993',
    });
    const settings = await fetchMonitorSettings();
    const bandwidth = await fetchMonitorBandwidth('9007199254740993');
    expect(settings.revision).toBe('0');
    expect(settings.dnsAutoSwitchEnabled).toBeUndefined();
    expect(bandwidth.revision).toBe('0');
    expect(bandwidth.consecutiveThreshold).toBeUndefined();
  });
  it('does not fetch node bandwidth until an explicit node is selected', async () => {
    services.monitorBandwidthService.Get.mockResolvedValue({
      nodeId: '9007199254740993',
    });
    const node = ref('');
    const ctx = context(() => useMonitorBandwidth(node));
    try {
      await nextTick();
      expect(services.monitorBandwidthService.Get).not.toHaveBeenCalled();
      node.value = '9007199254740993';
      await nextTick();
      await ctx.result.refetch();
      expect(services.monitorBandwidthService.Get).toHaveBeenCalledWith({
        nodeId: '9007199254740993',
      });
    } finally {
      ctx.stop();
    }
  });
  it('u-064 previews without issuance or caching and clears one-time issuance state explicitly', async () => {
    services.monitorPointService.PreviewInstallation.mockResolvedValue({
      ready: false,
      command: 'FAKE_M405_COMMAND_TEMPLATE',
      installToken: 'FAKE_M405_PREVIEW_MUST_NOT_ESCAPE',
      expiresAt: 'fake-expiry',
    });
    const preview = await fetchMonitorInstallation('9007199254740993');
    expect(preview.installToken).toBeUndefined();
    expect(preview.expiresAt).toBeUndefined();
    expect(services.monitorPointService.Installation).not.toHaveBeenCalled();
    const ctx = context(() => useIssueMonitorInstallation());
    try {
      services.monitorPointService.Installation.mockResolvedValue({
        ready: true,
        installToken: 'FAKE_M405_ONCE_ONLY',
      });
      await ctx.result.mutateAsync({
        id: '9007199254740993',
        revision: '5',
        version: 'FAKE_M405_VERSION',
        validForSeconds: 600,
      });
      expect(services.monitorPointService.Installation).toHaveBeenCalledWith({
        id: '9007199254740993',
        revision: '5',
        version: 'FAKE_M405_VERSION',
        validForSeconds: 600,
      });
      expect(ctx.client.getQueryCache().getAll()).toHaveLength(0);
      expect(ctx.client.getMutationCache().getAll()[0]?.options.gcTime).toBe(0);
      ctx.result.reset();
      await nextTick();
      expect(ctx.result.data.value).toBeUndefined();
    } finally {
      ctx.stop();
    }
  });
  it('sanitizes failed private issuance and revision conflicts before mutation error storage', async () => {
    const ctx = context(() => useIssueMonitorInstallation());
    try {
      services.monitorPointService.Installation.mockRejectedValue({
        message: 'FAKE_M405_SECRET_RESPONSE',
        config: { headers: { Authorization: 'FAKE_M405_CREDENTIAL' } },
        response: { data: { installToken: 'FAKE_M405_RESPONSE_TOKEN' } },
      });
      await expect(
        ctx.result.mutateAsync({
          id: '9',
          revision: '3',
          version: 'FAKE_M405_VERSION',
          validForSeconds: 600,
        }),
      ).rejects.toThrow('CDN_REQUEST_FAILED');
      expect(JSON.stringify(ctx.result.error.value)).not.toContain('FAKE_M405');
    } finally {
      ctx.stop();
    }
  });
});
