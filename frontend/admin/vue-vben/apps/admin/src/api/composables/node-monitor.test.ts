import { describe, expect, it, vi } from 'vitest';

import { PaginationQuery } from '../../transport/rest/pagination';
import { monitorPoints, monitorValue } from './node-monitor';

vi.mock('#/api/cdn-client', () => ({ cdnApiClient: {} }));
vi.mock('#/plugins/vue-query', () => ({ queryClient: {} }));
describe('m3-11 R-STAT-07/09 actual samples and units', () => {
  it('preserves missing values and explicit zero separately', () => {
    expect(monitorValue(undefined)).toBe('—');
    expect(monitorValue(Number.NaN)).toBe('—');
    expect(monitorValue(0)).toBe('0');
    expect(monitorValue(800, 1_000_000)).toBe('0.0008');
    expect(monitorValue(3600, 1_073_741_824)).not.toBe('0');
    expect(monitorValue('9007199254740993', 1, 0)).toBe(
      BigInt('9007199254740993').toLocaleString(),
    );
    expect(monitorValue('1073741824', 1_073_741_824)).toBe('1');
    expect(monitorValue(1_000_000, 1_000_000)).toBe('1');
  });
  it('keeps ranking in the metric query, without inherited inventory sorting', () => {
    const p = new PaginationQuery({
      paging: { page: 1, pageSize: 20 },
      orderBy: [],
      formValues: { rank_by__eq: 'cpu', range_minutes__eq: 5 },
    }).toRawParams();
    expect(p.orderBy).toBe('[]');
    expect(JSON.parse(p.query ?? '{}')).toEqual({
      rank_by__eq: 'cpu',
      range_minutes__eq: 5,
    });
  });
  it('retains real timestamps, reset gaps and missing minutes without invented zero', () => {
    const start = Date.parse('2026-10-24T00:00:00Z');
    expect(
      monitorPoints([
        { time: '2026-10-24T00:00:00Z', value: 2 },
        { time: '2026-10-24T00:01:00Z' },
        { time: '2026-10-24T00:03:00Z', value: 0 },
        { time: 'invalid', value: 1 },
      ]),
    ).toEqual([
      [start, 2],
      [start + 60_000, null],
      [start + 60_001, null],
      [start + 180_000, 0],
    ]);
    expect(monitorPoints([])).toEqual([]);
  });
});
