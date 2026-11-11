import { describe, expect, it } from 'vitest';

import {
  changedPackFields,
  editablePackFields,
  formatPackPrice,
  formatPackTime,
} from './pack-fields';

describe('m5-03 pack fields (R-PKG-09, R-PKG-14, U-069)', () => {
  it('keeps exact quantities, decimal prices and plan IDs in edits', () => {
    const row = {
      name: 'FAKE upgrade',
      planIds: ['12', '9007199254740993'],
      price: '99999999999999.000001',
      quantity: '9007199254740993',
      type: 'UPGRADE_PACK_TYPE_TRAFFIC' as const,
    };
    const original = editablePackFields('upgradePack', row);
    expect(original).toEqual(row);
    const reordered = editablePackFields('upgradePack', {
      ...row,
      planIds: [...row.planIds].reverse(),
    });
    expect(changedPackFields(original, reordered)).toEqual({});
    const forAllPlans = editablePackFields('upgradePack', {
      ...row,
      planIds: [],
    });
    expect(changedPackFields(original, forAllPlans)).toEqual({ planIds: [] });
  });

  it('retains separate traffic-pack byte and duration fields', () => {
    const fields = editablePackFields('trafficPack', {
      name: 'FAKE traffic',
      planIds: [],
      price: '0',
      quantity: '3',
      trafficBytes: '9223372036854775807',
      type: 'UPGRADE_PACK_TYPE_DOMAIN',
      validDays: 31,
    });
    expect(fields).toEqual({
      name: 'FAKE traffic',
      planIds: [],
      price: '0',
      trafficBytes: '9223372036854775807',
      validDays: 31,
    });
  });

  it('displays two decimal places and preserves exact sold timestamps', () => {
    expect(formatPackPrice('99999999999999.999999')).toBe('100000000000000.00');
    expect(formatPackPrice('12345678901234.984999')).toBe('12345678901234.98');
    expect(formatPackPrice('0')).toBe('0.00');
    expect(formatPackTime('2026-11-11T16:00:00.123456789Z')).toBe(
      '2026-11-12 00:00:00.123456789',
    );
  });
});
