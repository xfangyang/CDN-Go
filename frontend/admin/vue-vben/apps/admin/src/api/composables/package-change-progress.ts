import type { cdnservicev1_PackageChange as PackageChange } from '@cdn/api/cdn/admin';

const switchPhases = new Set([
  'CANCEL_CLEANUP',
  'COMPLETE',
  'DRAINING',
  'PUBLISHING',
  'SWITCHING_DNS',
  'WITHDRAWING',
]);

export function packageSwitchPhaseLabel(phase?: string) {
  return phase && switchPhases.has(phase)
    ? `packageChange.switchPhase.${phase}`
    : 'packageChange.unknown';
}

export function packageSwitchInProgress(
  record: Pick<PackageChange, 'phase' | 'status'>,
) {
  return (
    record.status === 'PUBLISHING' ||
    record.status === 'SWITCHING_DNS' ||
    record.status === 'DRAINING' ||
    (record.status === 'CANCELLED' && record.phase === 'CANCEL_CLEANUP')
  );
}

export function packageSwitchRetryId(
  record: Pick<PackageChange, 'id' | 'paused' | 'retryable'>,
) {
  return record.retryable === true &&
    record.paused !== true &&
    record.id &&
    /^[1-9]\d*$/.test(record.id)
    ? record.id
    : undefined;
}

export function packageSwitchFailureCode(value?: string) {
  return value && /^[A-Z][A-Z0-9_]{0,63}$/.test(value) ? value : undefined;
}
