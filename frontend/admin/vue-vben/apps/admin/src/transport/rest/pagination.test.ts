import { describe, expect, it } from 'vitest';

import { toPaginationTotal } from './pagination';

describe('m0-04 / 6.2(6): pagination total', () => {
  it.each([
    ['0', 0],
    ['42', 42],
    ['9007199254740991', Number.MAX_SAFE_INTEGER],
    [undefined, 0],
  ])('converts %s without losing precision', (input, expected) => {
    expect(toPaginationTotal(input)).toBe(expected);
  });

  it.each(['9007199254740992', '18446744073709551615'])(
    'rejects overflow %s',
    (input) => {
      expect(() => toPaginationTotal(input)).toThrow(
        'PAGINATION_TOTAL_OVERFLOW',
      );
    },
  );

  it.each([-1, 42, null, '', '-1', '1.5', '1e3', '+1', ' 1 ', '01'])(
    'rejects invalid totals %s',
    (input) => {
      expect(() => toPaginationTotal(input)).toThrow(
        'PAGINATION_TOTAL_INVALID',
      );
    },
  );
});
