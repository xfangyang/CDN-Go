import { describe, expect, it } from 'vitest';

import { afterLoginPath, sellerPages, storePages } from './navigation';

describe('m1-08 §14.1 portal return destinations', () => {
  it('preserves all known local pages and bigint renewal IDs', () => {
    for (const p of sellerPages)
      expect(afterLoginPath('seller', `/seller/${p.path}`)).toBe(
        `/seller/${p.path}`,
      );
    for (const p of storePages)
      expect(afterLoginPath('store', `/account/${p}`)).toBe(`/account/${p}`);
    expect(
      afterLoginPath('store', '/account/purchase?license=9007199254740993'),
    ).toBe('/account/purchase?license=9007199254740993');
  });
  it.each([
    undefined,
    ['//evil.invalid'],
    'https://evil.invalid',
    '//evil.invalid/account/orders',
    '/seller/overview',
    '/account/login?redirect=/account/login',
    '/account/../seller/overview',
    '/account/missing',
    String.raw`/account/\evil.invalid`,
  ])('rejects an untrusted store return target %s', (value) => {
    expect(afterLoginPath('store', value)).toBe('/account/orders');
  });
  it('does not forward arbitrary query strings, fragments or malformed IDs', () => {
    expect(
      afterLoginPath(
        'store',
        '/account/purchase?license=9007199254740993&token=TEST_ONLY#secret',
      ),
    ).toBe('/account/purchase?license=9007199254740993');
    expect(afterLoginPath('store', '/account/purchase?license=-1')).toBe(
      '/account/purchase',
    );
    expect(afterLoginPath('seller', '/account/orders')).toBe(
      '/seller/overview',
    );
    expect(
      afterLoginPath('seller', '/seller/licenses?activationCode=TEST_ONLY'),
    ).toBe('/seller/licenses');
  });
});
