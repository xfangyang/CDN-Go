import { describe, expect, it } from 'vitest';

import {
  changedCdnFields,
  filterL2LabelOption,
  l2ConditionKind,
  newL2Condition,
  normalizeNodeLabels,
  parseL2Expression,
  serializeL2Expression,
  validateL2Expression,
  validL2Id,
} from './l2-policy';

describe('m4-06 R-L2-01 U-065 finite recursive condition editor', () => {
  it('preserves a valid nested condition and adjacent uint64 IDs without flattening', () => {
    const raw = JSON.stringify({
      version: 1,
      match: {
        all: [
          {
            any: [
              { area_id: { eq: '9007199254740993' } },
              { area_id: { in: ['9007199254740992', '9223372036854775807'] } },
            ],
          },
          { is_overseas: false },
          { labels: { all: ['Case', 'case'] } },
          { labels: { any: ['blue'] } },
        ],
      },
    });
    const parsed = parseL2Expression(raw);
    expect(serializeL2Expression(parsed.match)).toBe(raw);
    expect(l2ConditionKind(parsed.match)).toBe('all');
    expect(validL2Id('9223372036854775808')).toBe(false);
    expect(validL2Id('01')).toBe(false);
    expect(validL2Id(9_007_199_254_740_992)).toBe(false);
  });
  it('rejects empty groups, unknown operations, mixed unions, bad labels and invalid IDs', () => {
    for (const match of [
      {},
      { all: [] },
      { any: [] },
      { lua: 'return true' },
      { is_overseas: true, labels: { any: ['x'] } },
      { area_id: { eq: '0' } },
      { area_id: { in: ['1', '1'] } },
      { area_id: { eq: '1', in: ['2'] } },
      { labels: { any: [] } },
      { labels: { all: ['x', 'x'] } },
      { labels: { any: [' padded '] } },
      { labels: { any: ['\n'] } },
      { is_overseas: null },
    ])
      expect(validateL2Expression({ version: 1, match })).toBe(false);
    expect(
      validateL2Expression({ version: 2, match: { is_overseas: true } }),
    ).toBe(false);
    expect(
      validateL2Expression({
        version: 1,
        match: { is_overseas: true },
        extra: true,
      }),
    ).toBe(false);
    expect(() => parseL2Expression('{}')).toThrow('L2_EXPRESSION_INVALID');
  });
  it('enforces backend depth and node count limits and retains explicit false', () => {
    let match = newL2Condition('overseas');
    for (let i = 0; i < 16; i++) match = { all: [match] };
    expect(validateL2Expression({ version: 1, match })).toBe(true);
    expect(validateL2Expression({ version: 1, match: { all: [match] } })).toBe(
      false,
    );
    expect(
      validateL2Expression({
        version: 1,
        match: {
          any: Array.from({ length: 256 }, () => ({ is_overseas: false })),
        },
      }),
    ).toBe(false);
    expect(serializeL2Expression({ is_overseas: false })).toContain('false');
    expect(newL2Condition('area_in')).toEqual({ area_id: { in: [] } });
    expect(newL2Condition('labels_all')).toEqual({ labels: { all: [] } });
  });
  it('trims and deduplicates administrator labels with case significance', () => {
    expect(normalizeNodeLabels([' Blue ', 'Blue', 'blue', ' a '])).toEqual([
      'Blue',
      'a',
      'blue',
    ]);
    expect(() => normalizeNodeLabels([' '])).toThrow('L2_LABEL_INVALID');
    expect(() => normalizeNodeLabels(['bad\u007Flabel'])).toThrow(
      'L2_LABEL_INVALID',
    );
    expect(filterL2LabelOption('case', { value: 'Case' })).toBe(false);
    expect(filterL2LabelOption('Case', { value: 'Case' })).toBe(true);
    expect(filterL2LabelOption('case', { value: 'case' })).toBe(true);
  });
  it('keeps explicit false, empty labels, no-L2 zero and changed fields only', () => {
    const original = {
      id: '9007199254740993',
      revision: '9007199254740995',
      isOverseas: true,
      labels: ['Case'],
      areaId: '9007199254740993',
      l2ConfigId: '9007199254740993',
    };
    expect(
      changedCdnFields(original, {
        isOverseas: false,
        labels: [],
        areaId: '9007199254740993',
        l2ConfigId: '0',
      }),
    ).toEqual({ isOverseas: false, labels: [], l2ConfigId: '0' });
    expect(original.labels).toEqual(['Case']);
  });
});
