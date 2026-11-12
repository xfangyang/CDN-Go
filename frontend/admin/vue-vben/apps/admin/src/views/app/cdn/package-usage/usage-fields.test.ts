import { dateUtil } from '@vben/utils';

import { describe, expect, it } from 'vitest';

import { formatUsageBandwidth, usageRange } from './usage-fields';

describe('m5-09 package usage ranges and samples (U-082, R-STAT-07/09)', () => {
  it('queries a complete local yesterday across a daylight-saving change', () => {
    const now = dateUtil.utc('2026-03-09T14:00:00Z');
    expect(usageRange('yesterday', 'America/New_York', undefined, now)).toEqual(
      {
        endAt: '2026-03-09T04:00:00.000Z',
        startAt: '2026-03-08T05:00:00.000Z',
      },
    );
  });

  it('recomputes the last seven calendar days from query time', () => {
    const timeZone = 'Asia/Tokyo';
    const first = usageRange(
      'week',
      timeZone,
      undefined,
      dateUtil.utc('2026-11-11T14:00:00Z'),
    );
    const second = usageRange(
      'week',
      timeZone,
      undefined,
      dateUtil.utc('2026-11-11T16:00:00Z'),
    );
    expect(first).toEqual({
      endAt: '2026-11-11T14:00:00.000Z',
      startAt: '2026-11-04T15:00:00.000Z',
    });
    expect(second).toEqual({
      endAt: '2026-11-11T16:00:00.000Z',
      startAt: '2026-11-05T15:00:00.000Z',
    });
  });

  it('rejects an incomplete, backwards or nonexistent custom range', () => {
    const timeZone = 'America/New_York';
    expect(() => usageRange('custom', timeZone, undefined)).toThrow();
    expect(() =>
      usageRange('custom', timeZone, [
        '2026-03-08 04:00:00',
        '2026-03-08 03:00:00',
      ]),
    ).toThrow();
    expect(() =>
      usageRange('custom', timeZone, [
        '2026-03-08 02:00:00',
        '2026-03-08 04:00:00',
      ]),
    ).toThrow();
  });

  it('preserves a reported zero and low fractional bandwidth', () => {
    expect(formatUsageBandwidth()).toBeUndefined();
    expect(formatUsageBandwidth(0)).toBe('0');
    expect(formatUsageBandwidth(8 / 60)).toBe(
      new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 }).format(
        8 / 60,
      ),
    );
  });
});
