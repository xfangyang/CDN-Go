import {
  changedPackageViolations,
  checkedPackageChangeQuote,
  createPackageChangeAttempts,
  formatPackageChangeAmount,
  packageCanChange,
  replacementPackageChangeQuote,
} from '@cdn/api';
import { describe, expect, it, vi } from 'vitest';

const selection = { id: '9007199254740993', targetPlanId: '2', waive: false };
const quote = {
  ...selection,
  chargedAmount: '4.250000',
  confirmation: 'FAKE_REVIEW_1',
  cycle: 'PACKAGE_BILLING_PERIOD_MONTH',
  difference: '4.250000',
  mode: 'NONE',
  newCost: '14.250000',
  refundedAmount: '0.000000',
  remainingValue: '10.000000',
  revision: '3',
  termAmount: '14.250000',
};

function review(value: unknown = quote) {
  const result = checkedPackageChangeQuote(value, selection);
  if (!result.quote) throw new Error('MISSING_FAKE_QUOTE');
  return { quote: result.quote, targetName: 'FAKE target plan' };
}

describe('m5-11 package change review and retry', () => {
  it('r-PKG-16 accepts active and traffic-exhausted packages', () => {
    const disabled = 'USER_PACKAGE_STATUS_DISABLED';
    const traffic = 'USER_PACKAGE_DISABLE_REASON_TRAFFIC_EXHAUSTED';
    expect(packageCanChange('USER_PACKAGE_STATUS_ACTIVE')).toBe(true);
    expect(packageCanChange(disabled, [traffic])).toBe(true);
    expect(
      packageCanChange(disabled, [
        traffic,
        'USER_PACKAGE_DISABLE_REASON_ADMIN',
      ]),
    ).toBe(false);
    expect(packageCanChange('USER_PACKAGE_STATUS_EXPIRED')).toBe(false);
  });

  it('r-PKG-18 keeps exact cents and rejects a mismatched or sub-cent quote', () => {
    expect(formatPackageChangeAmount('9007199254740993.995000')).toBe(
      '9007199254740994.00 USDT',
    );
    expect(formatPackageChangeAmount('-0.125000')).toBe('-0.13 USDT');
    expect(checkedPackageChangeQuote(quote, selection).quote?.id).toBe(
      selection.id,
    );
    for (const changes of [
      { id: '9007199254740992' },
      { difference: '4.250001' },
      { waive: true },
      { confirmation: '' },
    ]) {
      expect(() =>
        checkedPackageChangeQuote({ ...quote, ...changes }, selection),
      ).toThrow('INVALID_PACKAGE_CHANGE_QUOTE');
    }
  });

  it('r-PKG-17 reports each violation and has no executable quote', () => {
    const violations = [
      { code: 'WEBSITES', limit: 1, used: '2' },
      { code: 'CUSTOM_CC' },
    ];
    const blocked = {
      id: selection.id,
      mode: 'NONE',
      revision: '3',
      targetPlanId: selection.targetPlanId,
      violations,
    };
    expect(checkedPackageChangeQuote(blocked, selection)).toEqual({
      violations,
    });
    expect(
      changedPackageViolations({
        code: 409,
        metadata: { violations: JSON.stringify(violations) },
        reason: 'PACKAGE_CHANGE_RESOURCES_UNSUPPORTED',
      }),
    ).toEqual(violations);
  });

  it('u-084 requires another confirmation for a replacement quote', async () => {
    const attempts = createPackageChangeAttempts();
    const previous = review();
    const changed = {
      code: 409,
      metadata: {
        quote: JSON.stringify({
          ...quote,
          confirmation: 'FAKE_REVIEW_2',
          revision: '4',
        }),
      },
      reason: 'PACKAGE_CHANGE_QUOTE_CHANGED',
    };
    const send = vi.fn().mockRejectedValue(changed);
    await expect(attempts.submit('owner:package', previous, send)).rejects.toBe(
      changed,
    );
    expect(attempts.pending('owner:package')).toBeUndefined();
    expect(
      replacementPackageChangeQuote(changed, previous)?.quote?.revision,
    ).toBe('4');
    expect(send).toHaveBeenCalledTimes(1);
    expect(() =>
      replacementPackageChangeQuote(
        { ...changed, metadata: { quote: '{' } },
        previous,
      ),
    ).toThrow('INVALID_PACKAGE_CHANGE_METADATA');
  });

  it('§6.2 replays the exact reviewed request and key after an uncertain result', async () => {
    const attempts = createPackageChangeAttempts();
    const accepted = {
      change: { id: '2', toPlanId: '2' },
      orderId: '4',
      term: { id: '3' },
    };
    const send = vi
      .fn()
      .mockRejectedValueOnce(new Error('FAKE_NETWORK_FAILURE'))
      .mockResolvedValueOnce(accepted);
    const previous = review();
    await expect(
      attempts.submit('owner:package', previous, send),
    ).rejects.toThrow('FAKE_NETWORK_FAILURE');
    expect(attempts.pending('owner:package')).toBe(previous);
    await expect(
      attempts.submit('owner:package', review(), send),
    ).rejects.toThrow('PACKAGE_CHANGE_RESULT_UNCERTAIN');
    await expect(
      attempts.submit('owner:package', previous, send),
    ).resolves.toBe(accepted);
    expect(send.mock.calls[1]).toEqual(send.mock.calls[0]);
    expect(attempts.pending('owner:package')).toBeUndefined();
  });
});
