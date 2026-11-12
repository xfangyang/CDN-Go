import { packageChangeLabel } from '@cdn/api';
import { describe, expect, it } from 'vitest';

import {
  packageSwitchFailureCode,
  packageSwitchInProgress,
  packageSwitchPhaseLabel,
  packageSwitchRetryId,
} from './package-change-progress';

describe('package switch presentation (M5-12 / R-PKG-20)', () => {
  it('uses server retry eligibility and excludes expired paused records', () => {
    const id = '9007199254740993';
    expect(packageSwitchRetryId({ id, paused: false, retryable: true })).toBe(
      id,
    );
    expect(
      packageSwitchRetryId({ id, paused: false, retryable: false }),
    ).toBeUndefined();
    expect(
      packageSwitchRetryId({ id, paused: true, retryable: true }),
    ).toBeUndefined();
    expect(
      packageSwitchRetryId({ id: '0', paused: false, retryable: true }),
    ).toBeUndefined();
  });

  it('refreshes ongoing work including cancellation cleanup', () => {
    expect(
      packageSwitchInProgress({ phase: 'WITHDRAWING', status: 'DRAINING' }),
    ).toBe(true);
    expect(
      packageSwitchInProgress({ phase: 'CANCEL_CLEANUP', status: 'CANCELLED' }),
    ).toBe(true);
    expect(
      packageSwitchInProgress({ phase: 'COMPLETE', status: 'CANCELLED' }),
    ).toBe(false);
    expect(
      packageSwitchInProgress({ phase: 'PUBLISHING', status: 'FAILED' }),
    ).toBe(false);
    expect(
      packageSwitchInProgress({ phase: 'COMPLETE', status: 'COMPLETED' }),
    ).toBe(false);
  });

  it('labels withdrawal and cancellation without exposing raw errors', () => {
    expect(packageSwitchPhaseLabel('WITHDRAWING')).toBe(
      'packageChange.switchPhase.WITHDRAWING',
    );
    expect(packageChangeLabel('status', 'CANCELLED')).toBe(
      'packageChange.status.CANCELLED',
    );
    expect(packageSwitchPhaseLabel('UNRECOGNIZED')).toBe(
      'packageChange.unknown',
    );
    expect(packageSwitchFailureCode('PACKAGE_SWITCH_TIMEOUT')).toBe(
      'PACKAGE_SWITCH_TIMEOUT',
    );
    expect(packageSwitchFailureCode('FAKE provider response')).toBeUndefined();
  });
});
