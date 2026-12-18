import type { MyBan } from '#/api';

import { describe, expect, it } from 'vitest';

import { banListRequest } from '#/api/composables/bans';

import { blacklistCsv } from './export';

const row = (over: Partial<MyBan>): MyBan => ({
  bannedAt: '2026-12-18T10:00:00Z',
  expiresAt: '2026-12-18T10:10:00Z',
  id: '1',
  ip: '203.0.113.9',
  network: '203.0.113.9',
  nodeIds: ['5'],
  reason: 'CC',
  ruleRef: 'r1',
  siteDomain: 'www.example.test',
  siteId: '7',
  state: 'BAN_STATE_ACTIVE',
  unbannedAt: undefined,
  userId: '11',
  ...over,
});

describe('m7-07 block log', () => {
  it('exports one line per blocked client with a header', () => {
    const csv = blacklistCsv([
      row({}),
      row({ ip: '2001:db8::1', network: '2001:db8::/64' }),
    ]);
    expect(csv.split('\n')).toEqual([
      'ip,network,site,reason,rule,banned_at,expires_at',
      '203.0.113.9,203.0.113.9,www.example.test,CC,r1,2026-12-18T10:00:00Z,2026-12-18T10:10:00Z',
      '2001:db8::1,2001:db8::/64,www.example.test,CC,r1,2026-12-18T10:00:00Z,2026-12-18T10:10:00Z',
      '',
    ]);
  });

  it('keeps a value that would run as a spreadsheet formula, or holds a comma, as text', () => {
    const csv = blacklistCsv([
      row({ ruleRef: '=HYPERLINK("x")', siteDomain: 'a,b' }),
    ]);
    expect(csv).toContain(`"'=HYPERLINK(""x"")"`);
    expect(csv).toContain('"a,b"');
  });

  it('asks for the current or the past blocks of one site and address', () => {
    expect(
      banListRequest(
        'BAN_VIEW_CURRENT',
        { ip: ' 203.0.113.9 ', siteId: '7' },
        2,
        20,
      ),
    ).toEqual({
      ip: '203.0.113.9',
      page: 2,
      pageSize: 20,
      siteId: '7',
      userId: undefined,
      view: 'BAN_VIEW_CURRENT',
    });
    const all = banListRequest(
      'BAN_VIEW_HISTORY',
      { ip: '', siteId: '' },
      1,
      20,
    );
    expect(all.ip).toBeUndefined();
    expect(all.siteId).toBeUndefined();
  });
});
