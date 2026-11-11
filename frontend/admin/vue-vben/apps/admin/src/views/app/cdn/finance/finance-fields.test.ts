import { describe, expect, it } from 'vitest';

import { displayFinanceAmount, validPositiveFinanceAmount } from './display';
import {
  formatStatisticsDate,
  rechargeStatisticsRequest,
  validStatisticsTimeZone,
} from './finance-fields';

describe('m5-05 precise money and recharge reporting (U-070, U-073)', () => {
  it('formats signed amounts with two decimal places and validates exact input', () => {
    expect(displayFinanceAmount('-99999999999999.005001')).toBe(
      '-99999999999999.01',
    );
    expect(displayFinanceAmount('0.000001')).toBe('0.00');
    expect(validPositiveFinanceAmount('90071992547409.000001')).toBe(true);
    expect(validPositiveFinanceAmount('0.0000001')).toBe(false);
    expect(validPositiveFinanceAmount('0.000000')).toBe(false);
  });

  it('uses the authoritative zone for the request and local bucket dates', () => {
    const timeZone = validStatisticsTimeZone('Asia/Tokyo');
    const request = rechargeStatisticsRequest({
      endDate: '2026-11-12',
      interval: 'RECHARGE_STATISTICS_INTERVAL_DAY',
      startDate: '2026-11-11',
      timeZone,
      userId: '4294967295',
    });
    expect(request).toEqual({
      endAt: '2026-11-11T15:00:00.000Z',
      interval: 'RECHARGE_STATISTICS_INTERVAL_DAY',
      startAt: '2026-11-10T15:00:00.000Z',
      timeZone,
      userId: '4294967295',
    });
    expect(formatStatisticsDate('2026-11-10T15:00:00Z', timeZone)).toBe(
      '2026-11-11',
    );
  });

  it('uses calendar midnights across daylight saving time and rejects Local', () => {
    expect(
      rechargeStatisticsRequest({
        endDate: '2026-03-09',
        interval: 'RECHARGE_STATISTICS_INTERVAL_DAY',
        startDate: '2026-03-08',
        timeZone: 'America/New_York',
      }),
    ).toMatchObject({
      endAt: '2026-03-09T04:00:00.000Z',
      startAt: '2026-03-08T05:00:00.000Z',
    });
    expect(() => validStatisticsTimeZone('Local')).toThrow(
      'INVALID_FINANCE_ZONE',
    );
    expect(() => validStatisticsTimeZone('Invalid/Zone')).toThrow(
      'INVALID_FINANCE_ZONE',
    );
  });
});
