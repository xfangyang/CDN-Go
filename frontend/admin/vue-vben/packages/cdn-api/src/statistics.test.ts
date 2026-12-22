import type { Chart } from './statistics';

import { describe, expect, it } from 'vitest';

import {
  averageText,
  percentText,
  rangeQuery,
  rangeReady,
  regionCode,
  regionName,
  statChartOption,
  trafficCharts,
} from './statistics';

describe('statistics figures (M8)', () => {
  // R-STAT-07: a custom range is asked for only with both ends.
  it('sends the ends of a custom range only', () => {
    const custom = { from: '2026-12-22T00:00:00Z', to: '2026-12-22T01:00:00Z' };
    expect(rangeReady('CUSTOM')).toBe(false);
    expect(rangeReady('CUSTOM', custom)).toBe(true);
    expect(rangeQuery('H1', custom)).toEqual({
      from: undefined,
      range: 'H1',
      to: undefined,
    });
    expect(rangeQuery('CUSTOM', custom)).toEqual({
      from: custom.from,
      range: 'CUSTOM',
      to: custom.to,
    });
  });

  it('shows rates and averages only when there is something to divide by', () => {
    expect(percentText('1', '4')).toBe('25.00%');
    expect(percentText(0, 0)).toBe('-');
    expect(averageText(0.5, '2')).toBe('250 ms');
    expect(averageText(3, 2)).toBe('1.50 s');
    expect(averageText(0, 0)).toBe('-');
  });

  it('names countries in Chinese and finds the code again', () => {
    expect(regionName('CN')).toBe('中国');
    expect(regionName('未知')).toBe('未知');
    expect(regionCode(' 日本 ')).toBe('JP');
    expect(regionCode('US')).toBe('US');
  });

  it('leaves a gap where a rate has nothing to measure', () => {
    const points = [
      { hits: '1', requests: '4', time: '2026-12-22T00:00:00Z' },
      { requests: '0', time: '2026-12-22T00:01:00Z' },
    ];
    const [hitRate] = trafficCharts('quality', points, 60);
    expect(hitRate?.series[0]?.values).toEqual([25, null]);
    const qps = trafficCharts('basic', points, 60)[3];
    expect(qps?.series[0]?.values).toEqual([4 / 60, 0]);
    const option = statChartOption(
      hitRate as Chart,
      points.map((point) => point.time),
      60,
      'Asia/Shanghai',
      (name) => name,
    );
    expect(option.legend).toBeDefined();
    // A rate measured in one step only would be invisible without its dot.
    expect(option.series.map((series) => series.showSymbol)).toEqual([
      true,
      true,
    ]);
    expect(option.yAxis.max).toBe(100);
    expect(option.tooltip.valueFormatter(null)).toBe('-');
    expect(option.tooltip.valueFormatter(12.5)).toBe('12.5%');
  });
});
