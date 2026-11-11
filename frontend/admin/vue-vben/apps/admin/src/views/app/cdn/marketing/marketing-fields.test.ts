import { describe, expect, it } from 'vitest';

import {
  anyPeriod,
  marketingFormValues,
  marketingSaveValues,
} from './marketing-fields';

describe('m5-04 marketing fields (R-PKG-15, U-071, U-072)', () => {
  it('keeps exact decimal strings and empty applicability', () => {
    expect(
      marketingSaveValues('coupons', {
        code: '  fake-m504 ',
        discountType: 'MARKETING_DISCOUNT_TYPE_AMOUNT',
        discountValue: '12.345678',
        minAmount: '99999999999999.000001',
        totalLimit: '9007199254740993',
      }),
    ).toMatchObject({
      categories: [],
      code: '  fake-m504 ',
      discountValue: '12.345678',
      minAmount: '99999999999999.000001',
      perUserLimit: '0',
      planIds: [],
      totalLimit: '9007199254740993',
    });
  });

  it('preserves stored instants and clears the inapplicable period', () => {
    const existing = {
      category: 'MARKETING_CATEGORY_NEW',
      discountType: 'MARKETING_DISCOUNT_TYPE_PERCENT',
      discountValue: '80',
      duration: 'PACKAGE_BILLING_PERIOD_MONTH',
      endsAt: '2030-02-02T00:00:00.000001Z',
      startsAt: '2030-01-02T00:00:00.999999Z',
      userGroupIds: ['1', '9007199254740993'],
    } as const;
    const original = { ...existing, userGroupIds: [...existing.userGroupIds] };
    const form = marketingFormValues('rules', original);
    expect(form.startsAt).toBe('2030-01-02 08:00:00');
    expect(marketingSaveValues('rules', form, original)).toEqual({});
    expect(
      marketingSaveValues(
        'rules',
        {
          ...form,
          category: 'MARKETING_CATEGORY_UPGRADE_PACK',
          userGroupIds: [...original.userGroupIds].reverse(),
        },
        original,
      ),
    ).toEqual({
      category: 'MARKETING_CATEGORY_UPGRADE_PACK',
      duration: anyPeriod,
    });
  });

  it('converts wall time to UTC and clears explicit scopes', () => {
    const original = {
      categories: ['MARKETING_CATEGORY_RENEW' as const],
      planIds: ['9007199254740993'],
      startsAt: '2030-01-02T00:00:00Z',
    };
    expect(
      marketingSaveValues(
        'coupons',
        {
          ...marketingFormValues('coupons', original),
          categories: [],
          planIds: [],
          startsAt: '2030-01-02 08:10:00',
        },
        original,
      ),
    ).toEqual({
      categories: [],
      planIds: [],
      startsAt: '2030-01-02T00:10:00.000Z',
    });
  });
});
