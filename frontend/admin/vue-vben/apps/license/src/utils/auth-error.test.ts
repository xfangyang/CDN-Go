import { describe, expect, it, vi } from 'vitest';

import { authErrorMessage } from './auth-error';

vi.mock('#/locales', () => ({
  $t: (key: string) => key,
  $te: (key: string) => key === 'seller.authError.INVALID_CAPTCHA',
}));

describe('授权中心登录错误提示', () => {
  it('验证码、账号、动态码各有说明（R-AUTH-02）', () => {
    expect(authErrorMessage(new Error('INVALID_CAPTCHA'), 'account')).toBe(
      'seller.authError.INVALID_CAPTCHA',
    );
    expect(authErrorMessage(new Error('UNAUTHENTICATED'), 'totp')).toBe(
      'seller.authError.totp',
    );
    expect(authErrorMessage(new Error('HTTP_502'), 'account')).toBe(
      'seller.failed',
    );
  });
});
