import type {
  cdnservicev1_DNSFailure as CdnDNSFailure,
  cdnservicev1_DNSReconcileItem as CdnDNSReconcileItem,
  cdnservicev1_ApplyDNSReconcileRequest,
  cdnservicev1_RetryDNSFailureRequest,
} from '@cdn/api/cdn/admin';

import { i18n } from '@vben/locales';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { type PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type { CdnDNSFailure, CdnDNSReconcileItem };

export const dnsReconcileClasses = [
  'REFERENCED',
  'REPAIR_ADD',
  'REPAIR_UPDATE',
  'ORPHAN_CANDIDATE',
] as const;

const classColors: Record<string, string> = {
  REFERENCED: 'green',
  REPAIR_ADD: 'blue',
  REPAIR_UPDATE: 'orange',
  ORPHAN_CANDIDATE: 'red',
};
const blockedReasons = new Set([
  'AMBIGUOUS_OBJECT',
  'FOREIGN_RECORD',
  'PENDING_REMOVAL',
  'PROVIDER_METADATA_CHANGED',
  'TARGET_CHANGED',
  'UNRESOLVED_INTENT',
]);

export function dnsReconcileClassName(value?: string) {
  return dnsReconcileClasses.includes(value as never)
    ? i18n.global.t(`dns.reconcile.classes.${value}`)
    : value || '—';
}
export function dnsReconcileClassColor(value?: string) {
  return classColors[value || ''] || 'default';
}
export function dnsReconcileBlockedName(reason?: string) {
  if (!reason) return '';
  return blockedReasons.has(reason)
    ? i18n.global.t(`dns.reconcile.blocked.${reason}`)
    : i18n.global.t('dns.reconcile.blocked.UNKNOWN');
}
export function dnsReconcileActionName(action?: string) {
  return ['ADD', 'DELETE', 'UPDATE'].includes(action || '')
    ? i18n.global.t(`dns.reconcile.actions.${action}`)
    : i18n.global.t('dns.reconcile.inspect');
}

// R-DNS-03/04, U-062: an actionable row is still only a server preview.
// The server rechecks the complete object, fixed target and generation on Apply.
export function dnsReconcileCanApply(row?: CdnDNSReconcileItem) {
  if (
    !row?.rowKey ||
    !row.objectDigest ||
    !row.rootDomainId ||
    row.rootDomainId === '0' ||
    row.blockedReason
  )
    return false;
  switch (row.allowedAction) {
    case 'ADD': {
      return row.classification === 'REPAIR_ADD';
    }
    case 'DELETE': {
      return (
        row.classification === 'ORPHAN_CANDIDATE' && !!row.providerRecordId
      );
    }
    case 'UPDATE': {
      return (
        row.classification === 'REPAIR_UPDATE' &&
        !!row.stateId &&
        row.stateId !== '0' &&
        !!row.providerRecordId
      );
    }
    default: {
      return false;
    }
  }
}
export function dnsReconcileRequest(
  row: CdnDNSReconcileItem,
  confirmed: boolean,
): cdnservicev1_ApplyDNSReconcileRequest {
  if (!confirmed || !dnsReconcileCanApply(row))
    throw new Error('DNS_RECONCILE_CONFIRM_AGAIN');
  return {
    rootDomainId: row.rootDomainId,
    rowKey: row.rowKey,
    action: row.allowedAction,
    objectDigest: row.objectDigest,
    confirmed: true,
  };
}
export function dnsCompleteObject(raw?: string) {
  if (!raw) return '—';
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    // Pure local display fallback; keep the complete provider object visible.
    return raw;
  }
}
// A recovery-only operation verifies a known deletion result. It never renews
// permission to delete, and CANCELLED history remains unchanged. / R-DNS-04
export function dnsFailureCanRetry(row: CdnDNSFailure) {
  return (
    row.retryable === true &&
    (['FAILED', 'RETRY'].includes(row.task?.status || '') ||
      (row.task?.status === 'CANCELLED' && row.recoveryOnly === true))
  );
}
export function dnsManagedReadback(row: CdnDNSFailure) {
  return row.recoveryOnly && ['DELETE', 'UPSERT'].includes(row.operation || '');
}
export function dnsFailureActionName(row: CdnDNSFailure) {
  if (dnsManagedReadback(row)) return i18n.global.t('dns.errors.verifyManaged');
  return i18n.global.t(
    row.recoveryOnly ? 'dns.errors.verifyDelete' : 'cdn.retry',
  );
}
export function fetchDNSReconcile(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['dnsReconcile', query],
    retry: 0,
    staleTime: 0,
    queryFn: () => cdnApiClient.dNSReconcileService.List(query.toRawParams()),
  });
}
export function fetchDNSFailures(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['dnsFailures', query],
    retry: 0,
    staleTime: 0,
    queryFn: () => cdnApiClient.dNSReconcileService.Errors(query.toRawParams()),
  });
}
async function writeDNS<T>(call: () => Promise<T>): Promise<T> {
  try {
    return await call();
  } catch (error) {
    throw safeCdnRequestError(error);
  }
}
export function useApplyDNSReconcile() {
  return useMutation({
    mutationFn: (input: cdnservicev1_ApplyDNSReconcileRequest) =>
      writeDNS(() => cdnApiClient.dNSReconcileService.Apply(input)),
  });
}
export function useRetryDNSFailure() {
  return useMutation({
    mutationFn: (input: cdnservicev1_RetryDNSFailureRequest) =>
      writeDNS(() => cdnApiClient.dNSReconcileService.Retry(input)),
  });
}
