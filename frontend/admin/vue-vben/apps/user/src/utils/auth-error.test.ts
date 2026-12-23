import { describe, expect, it, vi } from 'vitest';

import { UserApiError } from '#/transport/rest/client';

import { authErrorMessage } from './auth-error';

vi.mock('#/locales', () => ({
  $t: (key: string) => key,
  $te: (key: string) => key === 'account.authError.INVALID_CAPTCHA',
}));
vi.mock('#/transport/rest/client', () => ({
  UserApiError: class extends Error {
    constructor(
      public status: number,
      message = '',
      public reason = '',
    ) {
      super(message);
    }
  },
}));

describe('用户端登录错误提示', () => {
  it('验证码错误有专门说明（R-AUTH-01）', () => {
    expect(
      authErrorMessage(new UserApiError(400, '验证码错误', 'INVALID_CAPTCHA')),
    ).toBe('account.authError.INVALID_CAPTCHA');
  });
  it('不把笼统的参数错误和底层错误显示出来', () => {
    expect(
      authErrorMessage(new UserApiError(400, '请求参数无效', 'BAD_REQUEST')),
    ).toBe('account.failed');
    expect(authErrorMessage(new TypeError('Failed to fetch'))).toBe(
      'account.failed',
    );
  });
});
