import { afterEach, describe, expect, it } from 'vitest';

import {
  dateInputToUTC,
  dateUtil,
  formatDateTime,
  setDisplayTimeZone,
} from '../date';

describe('m0-04 / 6.2(7): UTC and deployment timezone', () => {
  afterEach(() => setDisplayTimeZone('Asia/Shanghai'));

  it('displays UTC in Shanghai and preserves offsets and milliseconds', () => {
    expect(formatDateTime('2026-10-03T00:30:00Z')).toBe('2026-10-03 08:30:00');
    expect(formatDateTime('2026-10-03T08:30:00+08:00')).toBe(
      '2026-10-03 08:30:00',
    );
    expect(dateInputToUTC('2026-10-03 08:30:00.123')).toBe(
      '2026-10-03T00:30:00.123Z',
    );
  });

  it('interprets picker values as deployment wall time', () => {
    expect(dateInputToUTC(dateUtil('2026-10-03 08:30:00'))).toBe(
      '2026-10-03T00:30:00.000Z',
    );
    expect(dateInputToUTC('2026-10-03T00:30:00Z')).toBe(
      '2026-10-03T00:30:00.000Z',
    );
  });

  it('supports configured deployment zones and DST', () => {
    setDisplayTimeZone('America/New_York');
    expect(formatDateTime('2026-07-01T12:00:00Z')).toBe('2026-07-01 08:00:00');
    expect(formatDateTime('2026-01-01T12:00:00Z')).toBe('2026-01-01 07:00:00');
    expect(dateInputToUTC('2026-07-01 08:00:00')).toBe(
      '2026-07-01T12:00:00.000Z',
    );
  });

  it('rejects invalid configuration or date inputs', () => {
    expect(() => setDisplayTimeZone('invalid-zone')).toThrow();
    expect(() => dateInputToUTC('invalid')).toThrow();
    expect(formatDateTime('invalid')).toBe('');
    expect(formatDateTime('')).toBe('');
  });
});
