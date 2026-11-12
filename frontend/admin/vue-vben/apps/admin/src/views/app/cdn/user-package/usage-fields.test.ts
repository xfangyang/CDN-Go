import { describe, expect, it } from 'vitest';

import { normalizeTargetUsedBytes, normalizeUsageReason } from './usage-fields';

describe('m5-07 monthly usage adjustment input (U-078, R-PKG-10)', () => {
  it.each([
    ['0', '0'],
    [' 0000 ', '0'],
    [' 0009007199254740993 ', '9007199254740993'],
    ['9223372036854775807', '9223372036854775807'],
  ])('preserves the exact target %s', (input, expected) => {
    expect(normalizeTargetUsedBytes(input)).toBe(expected);
  });

  it.each([
    '',
    '-1',
    '+1',
    '1.0',
    '1e3',
    '1,024',
    '１２',
    '9223372036854775808',
    '10000000000000000000',
    1,
  ])('rejects an invalid byte value %s', (input) => {
    expect(normalizeTargetUsedBytes(input)).toBeUndefined();
  });

  it('requires a trimmed reason and counts Unicode code points', () => {
    const limit = '𠮷'.repeat(512);
    expect(normalizeUsageReason(` \n\u0085${limit}\t `)).toBe(limit);
    expect(normalizeUsageReason(`${limit}字`)).toBeUndefined();
    expect(normalizeUsageReason(' \n\t\u0085 ')).toBeUndefined();
  });
});
