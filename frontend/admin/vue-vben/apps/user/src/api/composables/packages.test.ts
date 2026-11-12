import { beforeEach, describe, expect, it, vi } from 'vitest';

import {
  changedPackageQuote,
  checkedPackageQuote,
  normalizeUserPackageName,
  priceChangedReason,
  usePackageCheckout,
} from './packages';

const mocks = vi.hoisted(() => ({
  ApiError: class extends Error {
    constructor(
      readonly status: number,
      readonly reason: string,
      readonly metadata: Record<string, string> = {},
    ) {
      super(reason);
    }
  },
  auth: { profile: { id: 1000 }, sessionVersion: 0, token: 'FAKE' },
  checkout: vi.fn(),
}));

vi.mock('@cdn/api/user', () => ({
  createMyPackagePurchaseServiceClient: (headers: Record<string, string>) => ({
    Checkout: (request: unknown) => mocks.checkout(headers, request),
  }),
}));
vi.mock('#/api/client', () => ({ userApi: {} }));
vi.mock('#/plugins/vue-query', () => ({
  userQueryClient: { invalidateQueries: vi.fn() },
}));
vi.mock('#/stores/auth', () => ({ useUserAuth: () => mocks.auth }));
vi.mock('#/transport/rest/client', () => ({
  createUserTransport: (headers: Record<string, string>) => headers,
  UserApiError: mocks.ApiError,
}));

const quote = {
  afterMarketingAmount: '90071992547409.000001',
  confirmation: 'FAKE ORIGINAL QUOTE',
  couponDiscountAmount: '0.000000',
  currency: 'USDT',
  discountAmount: '0.000000',
  marketingDiscountAmount: '0.000000',
  originalAmount: '90071992547409.000001',
  payableAmount: '90071992547409.000001',
};
const replacement = {
  ...quote,
  afterMarketingAmount: '90071992547409.000002',
  confirmation: 'FAKE REPLACEMENT QUOTE',
  originalAmount: '90071992547409.000002',
  payableAmount: '90071992547409.000002',
};
const review = {
  choice: 'Monthly',
  name: 'FAKE M509 checkout',
  quote,
  selection: {
    category: 'MARKETING_CATEGORY_NEW' as const,
    packId: undefined,
    period: 'PACKAGE_BILLING_PERIOD_MONTH' as const,
    planId: '9007199254740993',
    userPackageId: undefined,
  },
  target: 'FAKE M509 catalog',
};
const receipt = { order: { orderNo: 'FAKE-ORDER' }, package: { id: '42' } };

describe('m5-09 purchase confirmation (R-FIN-04, U-074)', () => {
  beforeEach(() => {
    mocks.auth.profile.id++;
    mocks.auth.sessionVersion++;
    mocks.checkout.mockReset();
  });

  it('preserves all six decimal places and rejects rounded or missing quote fields', () => {
    expect(checkedPackageQuote(quote).payableAmount).toBe(
      '90071992547409.000001',
    );
    expect(() =>
      checkedPackageQuote({ ...quote, payableAmount: '1.00000' }),
    ).toThrow('INVALID_PACKAGE_QUOTE');
    expect(() => checkedPackageQuote({ ...quote, confirmation: '' })).toThrow(
      'INVALID_PACKAGE_QUOTE',
    );
  });

  it('reads replacement metadata only for the price change conflict', () => {
    const metadata = { quote: JSON.stringify(replacement) };
    expect(
      changedPackageQuote(
        new mocks.ApiError(409, priceChangedReason, metadata),
      ),
    ).toEqual(replacement);
    expect(
      changedPackageQuote(new mocks.ApiError(409, 'OTHER', metadata)),
    ).toBeUndefined();
    expect(() =>
      changedPackageQuote(new mocks.ApiError(409, priceChangedReason)),
    ).toThrow('INVALID_PACKAGE_QUOTE');
  });

  it('replays the reviewed request with the same key after the response is lost', async () => {
    mocks.checkout.mockRejectedValueOnce(new TypeError('FAKE NETWORK LOSS'));
    mocks.checkout.mockResolvedValueOnce(receipt);
    const first = usePackageCheckout();
    await expect(first.checkout(review)).rejects.toThrow('FAKE NETWORK LOSS');
    const resumed = usePackageCheckout();
    const pending = resumed.pending();
    expect(pending).toBe(review);
    if (!pending) throw new Error('Missing pending purchase');
    await expect(resumed.checkout(pending)).resolves.toEqual(receipt);
    expect(mocks.checkout.mock.calls[0]).toEqual(mocks.checkout.mock.calls[1]);
    expect(resumed.pending()).toBeUndefined();
  });

  it('keeps a lost result scoped to the authenticated customer', async () => {
    mocks.checkout.mockRejectedValueOnce(new TypeError('FAKE NETWORK LOSS'));
    const first = usePackageCheckout();
    await expect(first.checkout(review)).rejects.toThrow();
    mocks.auth.profile.id++;
    expect(usePackageCheckout().pending()).toBeUndefined();
    mocks.auth.profile.id--;
    expect(usePackageCheckout().pending()).toBe(review);
  });

  it('retains the key while the backend reports the original request is in progress', async () => {
    const busy = new mocks.ApiError(409, 'IDEMPOTENCY_IN_PROGRESS');
    mocks.checkout.mockRejectedValueOnce(busy);
    mocks.checkout.mockResolvedValueOnce(receipt);
    const action = usePackageCheckout();
    await expect(action.checkout(review)).rejects.toBe(busy);
    expect(action.pending()).toBe(review);
    await expect(action.checkout(review)).resolves.toEqual(receipt);
    expect(mocks.checkout.mock.calls[0]).toEqual(mocks.checkout.mock.calls[1]);
  });

  it('opens a new attempt only when the replacement quote is explicitly confirmed', async () => {
    const changed = new mocks.ApiError(409, priceChangedReason, {
      quote: JSON.stringify(replacement),
    });
    mocks.checkout.mockRejectedValueOnce(changed);
    mocks.checkout.mockResolvedValueOnce(receipt);
    const action = usePackageCheckout();
    await expect(action.checkout(review)).rejects.toBe(changed);
    expect(action.pending()).toBeUndefined();
    expect(mocks.checkout).toHaveBeenCalledTimes(1);
    await expect(
      action.checkout({ ...review, quote: replacement }),
    ).resolves.toEqual(receipt);
    const [initial, updated] = mocks.checkout.mock.calls;
    expect(updated?.[0]).not.toEqual(initial?.[0]);
    expect(updated?.[1]).toMatchObject({
      confirmation: replacement.confirmation,
    });
  });
});

describe('m5-09 package name (R-PKG-02)', () => {
  it('trims Unicode whitespace and measures names in UTF-8 bytes', () => {
    const limit = '𠮷'.repeat(32);
    expect(normalizeUserPackageName(`\u0085${limit}\t`)).toBe(limit);
    expect(() => normalizeUserPackageName(`${limit}字`)).toThrow(
      'INVALID_USER_PACKAGE_NAME',
    );
  });

  it('requires names for rename and permits the default name during purchase', () => {
    expect(() => normalizeUserPackageName('  ')).toThrow(
      'INVALID_USER_PACKAGE_NAME',
    );
    expect(normalizeUserPackageName('  ', true)).toBe('');
    expect(() => normalizeUserPackageName('bad\0name')).toThrow(
      'INVALID_USER_PACKAGE_NAME',
    );
  });
});
