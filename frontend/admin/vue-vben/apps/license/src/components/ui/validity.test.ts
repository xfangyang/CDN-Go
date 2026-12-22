import { describe, expect, it } from 'vitest';

import { validity } from './validity';

const now = Date.parse('2026-06-11T00:00:00Z');

describe('licence validity track', () => {
  it('reports the days left and the share used', () => {
    expect(
      validity('2026-06-01T00:00:00Z', '2026-09-09T00:00:00Z', now),
    ).toEqual({ daysLeft: 90, used: 10, state: 'running' });
  });

  it('flags the last thirty days and expiry', () => {
    expect(
      validity('2026-05-01T00:00:00Z', '2026-06-21T00:00:00Z', now)?.state,
    ).toBe('ending');
    expect(
      validity('2026-01-01T00:00:00Z', '2026-06-01T00:00:00Z', now),
    ).toEqual({ daysLeft: 0, used: 100, state: 'expired' });
  });

  it('draws nothing without a term', () => {
    expect(validity(undefined, undefined, now)).toBeUndefined();
  });
});
