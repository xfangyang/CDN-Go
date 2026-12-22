import { describe, expect, it } from 'vitest';

import {
  bandwidthAmount,
  byteAmount,
  change,
  dateTimeText,
  moneyText,
  pointLabel,
  trendOption,
} from './overview';

describe('m8-06 overview figures', () => {
  it('scales bytes by 1024 and bandwidth by 1000', () => {
    expect(byteAmount('1536')).toEqual({ unit: 'KB', value: '1.50' });
    expect(byteAmount(undefined)).toEqual({ unit: 'B', value: '0' });
    expect(bandwidthAmount('2250')).toEqual({ unit: 'Kbps', value: '2.25' });
  });

  it('reports growth from nothing as new instead of a percentage', () => {
    expect(change('5', '0')).toEqual({ kind: 'new' });
    expect(change('0', '0')).toEqual({ kind: 'flat' });
    expect(change('150', '100')).toEqual({ kind: 'up', percent: '50.0%' });
    expect(change('50', '100')).toEqual({ kind: 'down', percent: '50.0%' });
  });

  it('trims a server decimal and labels points in the site time zone', () => {
    expect(moneyText('200.000000')).toBe('200');
    expect(moneyText('0.500000')).toBe('0.5');
    expect(moneyText('100')).toBe('100');
    expect(pointLabel('2026-12-22T00:05:00Z', 300, 'Asia/Shanghai')).toContain(
      '08:05',
    );
  });

  it('writes a moment in the given zone', () => {
    expect(dateTimeText('2026-12-22T00:05:09Z', 'Asia/Shanghai')).toBe(
      '2026-12-22 08:05:09',
    );
    expect(dateTimeText(undefined)).toBe('');
  });

  it('plots the chosen metric of every point', () => {
    const option = trendOption(
      [{ bytes: '9', requests: '7', time: '2026-12-22T00:00:00Z' }],
      'requests',
      300,
      'UTC',
      'requests',
    );
    expect(option.series[0]?.data).toEqual([7]);
  });
});
