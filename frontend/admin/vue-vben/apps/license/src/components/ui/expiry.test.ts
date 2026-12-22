import { describe, expect, it } from 'vitest';

import { endingSoon, expiryByMonth } from './expiry';

const now = new Date(2026, 11, 22).getTime();
const at = (year: number, month: number, day: number) =>
  new Date(year, month - 1, day).toISOString();
const terms = [
  { expiresAt: at(2026, 12, 28), status: 'LICENSE_STATUS_ACTIVE' },
  { expiresAt: at(2027, 1, 15), status: 'LICENSE_STATUS_SUSPENDED' },
  { expiresAt: at(2027, 1, 20), status: 'LICENSE_STATUS_REVOKED' },
  { expiresAt: at(2026, 11, 1), status: 'LICENSE_STATUS_ACTIVE' },
  { expiresAt: at(2028, 3, 1), status: 'LICENSE_STATUS_ACTIVE' },
  { status: 'LICENSE_STATUS_ACTIVE' },
];

describe('licence expiry summary', () => {
  it('counts only live licences ending in the window', () => {
    expect(endingSoon(terms, now)).toBe(2);
  });

  it('buckets expiries by month and skips past, revoked and far ones', () => {
    const months = expiryByMonth(terms, now);
    expect(months).toHaveLength(12);
    expect(months[0]).toEqual({ count: 1, month: 12, year: 2026 });
    expect(months[1]).toEqual({ count: 1, month: 1, year: 2027 });
    expect(months.reduce((sum, item) => sum + item.count, 0)).toBe(2);
  });
});
