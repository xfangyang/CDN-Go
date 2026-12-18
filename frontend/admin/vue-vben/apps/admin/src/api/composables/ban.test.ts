import { describe, expect, it } from 'vitest';

import { cdnBanRequest } from './ban';

describe('m7-07 admin block log', () => {
  it('trims the filters and leaves out the empty ones', () => {
    expect(
      cdnBanRequest(
        'BAN_VIEW_CURRENT',
        { ip: ' 203.0.113.9 ', siteId: '', userId: ' 11 ' },
        2,
        20,
      ),
    ).toEqual({
      ip: '203.0.113.9',
      page: 2,
      pageSize: 20,
      siteId: undefined,
      userId: '11',
      view: 'BAN_VIEW_CURRENT',
    });
  });
});
