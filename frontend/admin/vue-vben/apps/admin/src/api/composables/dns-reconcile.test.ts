import type { CdnDNSFailure, CdnDNSReconcileItem } from './dns-reconcile';

import { createApp, effectScope } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { PaginationQuery } from '#/transport/rest/pagination';

import {
  dnsCompleteObject,
  dnsFailureActionName,
  dnsFailureCanRetry,
  dnsReconcileBlockedName,
  dnsReconcileCanApply,
  dnsReconcileRequest,
  fetchDNSFailures,
  fetchDNSReconcile,
  useApplyDNSReconcile,
  useRetryDNSFailure,
} from './dns-reconcile';

const methods = vi.hoisted(() => ({
  Apply: vi.fn(),
  Errors: vi.fn(),
  List: vi.fn(),
  Retry: vi.fn(),
}));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: { dNSReconcileService: methods },
}));
vi.mock('@vben/locales', () => ({
  i18n: { global: { t: (key: string) => key } },
}));
vi.mock('#/plugins/vue-query', () => ({
  queryClient: new QueryClient(),
}));

function row(values: Partial<CdnDNSReconcileItem> = {}): CdnDNSReconcileItem {
  return {
    rowKey: 'state:9007199254740993',
    classification: 'REPAIR_UPDATE',
    rootDomainId: '9007199254740995',
    stateId: '9007199254740993',
    provider: 'cloudflare',
    zoneId: 'FAKE_M404_ZONE',
    fqdn: 'managed.example.test',
    providerRecordId: 'FAKE_M404_NATIVE_ID',
    generation: '9007199254740997',
    actualJson: '{"Values":["192.0.2.41","192.0.2.42"]}',
    desiredJson: '{"Values":["192.0.2.43"]}',
    objectDigest: 'FAKE_M404_COMPLETE_OBJECT_DIGEST',
    allowedAction: 'UPDATE',
    blockedReason: '',
    ...values,
  };
}
beforeEach(() => vi.clearAllMocks());

describe('m4-04 R-DNS-02/03/04, U-062 reconciliation boundaries', () => {
  it('requires explicit per-object confirmation and keeps bigint identities as strings', () => {
    const source = row();
    expect(() => dnsReconcileRequest(source, false)).toThrow(
      'DNS_RECONCILE_CONFIRM_AGAIN',
    );
    expect(dnsReconcileRequest(source, true)).toEqual({
      rootDomainId: '9007199254740995',
      rowKey: 'state:9007199254740993',
      action: 'UPDATE',
      objectDigest: 'FAKE_M404_COMPLETE_OBJECT_DIGEST',
      confirmed: true,
    });
    expect(source.generation).toBe('9007199254740997');
    expect(
      dnsReconcileCanApply(
        row({
          classification: 'ORPHAN_CANDIDATE',
          stateId: '0',
          allowedAction: 'DELETE',
        }),
      ),
    ).toBe(true);
    expect(
      dnsReconcileCanApply(
        row({ classification: 'REPAIR_ADD', allowedAction: 'ADD' }),
      ),
    ).toBe(true);
  });
  it('does not turn foreign objects, unresolved creates or inconsistent action metadata into write authorization', () => {
    for (const blockedReason of [
      'FOREIGN_RECORD',
      'UNRESOLVED_INTENT',
      'PENDING_REMOVAL',
      'PROVIDER_METADATA_CHANGED',
      'AMBIGUOUS_OBJECT',
      'TARGET_CHANGED',
      'NEW_SERVER_BLOCK',
    ]) {
      expect(dnsReconcileCanApply(row({ blockedReason }))).toBe(false);
      expect(() => dnsReconcileRequest(row({ blockedReason }), true)).toThrow();
    }
    for (const values of [
      { stateId: '0' },
      { providerRecordId: '' },
      { objectDigest: '' },
      { rowKey: '' },
      { rootDomainId: '0' },
      { classification: 'REFERENCED' },
      { allowedAction: 'DELETE' },
      { allowedAction: 'ADD' },
      { allowedAction: '' },
    ])
      expect(dnsReconcileCanApply(row(values))).toBe(false);
    expect(dnsReconcileBlockedName('NEW_SERVER_BLOCK')).toBe(
      'dns.reconcile.blocked.UNKNOWN',
    );
  });
  it('preserves every native value and applicable field in the full-object display', () => {
    const complete = {
      ID: 'FAKE_M404_NATIVE_ID',
      ZoneID: 'FAKE_M404_ZONE',
      Name: 'all.example.test',
      Type: 'A',
      Line: 'default',
      Values: ['192.0.2.41', '192.0.2.42'],
      TTL: 600,
      Weight: 3,
      Status: 'enabled',
    };
    expect(JSON.parse(dnsCompleteObject(JSON.stringify(complete)))).toEqual(
      complete,
    );
    expect(dnsCompleteObject('not-json')).toBe('not-json');
    expect(dnsCompleteObject()).toBe('—');
  });
  it('labels persisted deletion intent as verification only and refuses unrelated cancelled history', () => {
    for (const status of ['FAILED', 'RETRY', 'CANCELLED']) {
      const failure = {
        task: { status, id: '9007199254740999', revision: '3' },
        retryable: true,
        recoveryOnly: true,
      } as CdnDNSFailure;
      expect(dnsFailureCanRetry(failure)).toBe(true);
      expect(dnsFailureActionName(failure)).toBe('dns.errors.verifyDelete');
    }
    for (const failure of [
      { task: { status: 'CANCELLED' }, retryable: true, recoveryOnly: false },
      { task: { status: 'CANCELLED' }, retryable: false, recoveryOnly: true },
      { task: { status: 'RUNNING' }, retryable: true, recoveryOnly: true },
      { task: { status: 'SUCCEEDED' }, retryable: true, recoveryOnly: false },
    ])
      expect(dnsFailureCanRetry(failure as CdnDNSFailure)).toBe(false);
    const ordinary = {
      task: { status: 'FAILED' },
      retryable: true,
      recoveryOnly: false,
    } as CdnDNSFailure;
    expect(dnsFailureCanRetry(ordinary)).toBe(true);
    expect(dnsFailureActionName(ordinary)).toBe('cdn.retry');
  });
  it('queries the exact root ID through the generated read-only service and does not invoke writes', async () => {
    methods.List.mockResolvedValue({ items: [], total: '0' });
    methods.Errors.mockResolvedValue({ items: [], total: '0' });
    await fetchDNSReconcile(
      new PaginationQuery({
        paging: { page: 1, pageSize: 20 },
        formValues: { root_domain_id: '9007199254740995' },
        orderBy: [],
      }),
    );
    expect(JSON.parse(methods.List.mock.calls[0]?.[0].query)).toEqual({
      root_domain_id: '9007199254740995',
    });
    await fetchDNSFailures(
      new PaginationQuery({
        formValues: { id: '9007199254740993', status__eq: 'FAILED' },
        orderBy: ['-id'],
      }),
    );
    expect(JSON.parse(methods.Errors.mock.calls[0]?.[0].query)).toEqual({
      id: '9007199254740993',
      status__eq: 'FAILED',
    });
    expect(methods.Apply).not.toHaveBeenCalled();
    expect(methods.Retry).not.toHaveBeenCalled();
  });
  it('queues only the generated request and retries using the original exact task revision', async () => {
    const client = new QueryClient();
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const mutations = app.runWithContext(() =>
      scope.run(() => ({
        apply: useApplyDNSReconcile(),
        retry: useRetryDNSFailure(),
      })),
    );
    if (!mutations) throw new Error('M404 fixture scope unavailable');
    try {
      const queued = { id: '9007199254740999', status: 'PENDING' };
      methods.Apply.mockResolvedValue(queued);
      methods.Retry.mockResolvedValue(queued);
      expect(
        await mutations.apply.mutateAsync(dnsReconcileRequest(row(), true)),
      ).toEqual(queued);
      await mutations.retry.mutateAsync({
        id: '9007199254740999',
        revision: '9007199254741001',
      });
      expect(methods.Retry).toHaveBeenCalledWith({
        id: '9007199254740999',
        revision: '9007199254741001',
      });
      methods.Apply.mockRejectedValue({
        message: 'fixture transport failed',
        config: { headers: { Authorization: 'FAKE_M404_CREDENTIAL' } },
      });
      await expect(
        mutations.apply.mutateAsync(dnsReconcileRequest(row(), true)),
      ).rejects.toThrow('CDN_REQUEST_FAILED');
      expect(JSON.stringify(mutations.apply.error.value)).not.toContain(
        'FAKE_M404_CREDENTIAL',
      );
    } finally {
      scope.stop();
      client.clear();
    }
  });
});
