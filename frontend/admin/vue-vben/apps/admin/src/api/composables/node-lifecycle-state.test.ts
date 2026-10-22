import { describe, expect, it } from 'vitest';

import {
  nodeOperationIsCurrent,
  nodeOperationNeedsRefresh,
  nodeOperationOptionalId,
} from './node-lifecycle-state';

describe('m3-07 accepted operation identity', () => {
  it('does not render or stop polling for an older DONE response', () => {
    const old = { id: '9007199254741993', status: 'DONE' };
    expect(nodeOperationIsCurrent(old, '9007199254741994')).toBe(false);
    expect(nodeOperationNeedsRefresh(old, '9007199254741994')).toBe(true);
    expect(nodeOperationNeedsRefresh(undefined, '9007199254741994')).toBe(true);
  });
  it('allows completion only for the expected bigint operation and keeps pending work polling', () => {
    const current = { id: '9007199254741994', status: 'DONE' };
    expect(nodeOperationIsCurrent(current, '9007199254741994')).toBe(true);
    expect(nodeOperationNeedsRefresh(current, '9007199254741994')).toBe(false);
    expect(
      nodeOperationNeedsRefresh({ ...current, status: 'WAITING' }, current.id),
    ).toBe(true);
    expect(nodeOperationIsCurrent(current)).toBe(true);
  });
  it('normalizes absent uint64 IDs without coercing valid bigint strings', () => {
    expect(nodeOperationOptionalId('0')).toBeUndefined();
    expect(nodeOperationOptionalId(undefined)).toBeUndefined();
    expect(nodeOperationOptionalId('9007199254741994')).toBe(
      '9007199254741994',
    );
  });
});
