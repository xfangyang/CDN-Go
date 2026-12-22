import { describe, expect, it } from 'vitest';

import {
  collectLogFile,
  downloadsUnfinished,
  filterFromRoute,
  logQuery,
  rankingLogQuery,
  wafTrendOption,
} from './logs';

const window = {
  from: '2026-12-22T10:00:00Z',
  to: '2026-12-22T10:05:00Z',
};

describe('log pages (M8-04/05)', () => {
  it('sends only the conditions its kind of log has', () => {
    expect(
      logQuery('STREAM', {
        clientIp: ' 203.0.113.0/24 ',
        host: 'a.example.test',
        port: 443,
        range: 'H1',
        status: 404,
      }),
    ).toEqual({
      clientIp: '203.0.113.0/24',
      from: undefined,
      kind: 'STREAM',
      port: 443,
      range: 'H1',
      to: undefined,
    });
  });

  it('leads from a ranking row to the same lines (R-STAT-05)', () => {
    const query = rankingLogQuery(
      'ACCESS',
      'IP',
      { key: '203.0.113.*', userId: '2' },
      window,
    );
    expect(query).toEqual({
      ...window,
      dimension: 'IP',
      userId: '2',
      value: '203.0.113.*',
    });
    expect(filterFromRoute(query ?? {})).toEqual({
      custom: window,
      dimension: 'IP',
      range: 'CUSTOM',
      userId: '2',
      value: '203.0.113.*',
    });
    expect(
      rankingLogQuery('STREAM', 'IP', { key: '203.0.113.*' }, window),
    ).toEqual({ ...window, clientIp: '203.0.113.0/24' });
    expect(
      rankingLogQuery('STREAM', 'PORT', { key: '3306', port: 3306 }, window),
    ).toEqual({ ...window, port: '3306' });
    // A row without a host or of an unknown region has nothing to search for.
    expect(rankingLogQuery('ACCESS', 'DOMAIN', { key: '' }, window)).toBeNull();
    expect(
      rankingLogQuery('STREAM', 'CITY', { key: 'Tokyo' }, window),
    ).toBeNull();
  });

  it('puts a file back together from its pieces', async () => {
    const offsets: number[] = [];
    const file = await collectLogFile(async (offset) => {
      offsets.push(offset);
      return {
        content: btoa(offset === 0 ? 'abc' : 'de'),
        fileName: 'access-log-1.csv.gz',
        size: '5',
      };
    });
    expect(offsets).toEqual([0, 3]);
    expect(file.name).toBe('access-log-1.csv.gz');
    expect(file.blob.size).toBe(5);
    await expect(
      collectLogFile(async () => ({ content: '', size: '5' })),
    ).rejects.toThrow();
  });

  it('keeps reading the list while a file is being built', () => {
    expect(downloadsUnfinished([{ status: 'DONE' }])).toBe(false);
    expect(
      downloadsUnfinished([{ status: 'DONE' }, { status: 'PENDING' }]),
    ).toBe(true);
    expect(downloadsUnfinished(undefined)).toBe(false);
  });

  it('stacks blocked and observed hits', () => {
    const option = wafTrendOption(
      [{ blocked: '3', time: window.from }],
      60,
      'Asia/Shanghai',
      { blocked: 'b', observed: 'o' },
    );
    expect(option.series.map((series) => series.data)).toEqual([[3], [0]]);
    expect(option.series.every((series) => series.stack === 'waf')).toBe(true);
  });
});
