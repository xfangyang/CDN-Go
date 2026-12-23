import { describe, expect, it, vi } from 'vitest';

import { authErrorMessage, isLoginStepOver } from './auth-error';

vi.mock('#/locales', () => ({
  $t: (key: string) => key,
  $te: (key: string) => key.endsWith('.INVALID_CAPTCHA'),
}));

const failure = (reason: string, message = '') => ({
  isAxiosError: true,
  message: 'Request failed with status code 400',
  response: { data: { message, reason } },
});

describe('管理端登录错误提示', () => {
  it('按后端原因翻译，不显示底层请求错误（R-AUTH-01）', () => {
    expect(authErrorMessage(failure('INVALID_CAPTCHA'), 'fallback')).toBe(
      'ui.request.reason.INVALID_CAPTCHA',
    );
  });
  it('密码规则直接显示后端给的说明', () => {
    expect(
      authErrorMessage(failure('WEAK_PASSWORD', '至少 8 位'), 'fallback'),
    ).toBe('至少 8 位');
  });
  it('只有步骤作废时才回登录页（R-AUTH-02）', () => {
    expect(isLoginStepOver(failure('MFA_CODE_INVALID'))).toBe(false);
    expect(isLoginStepOver(failure('MFA_ATTEMPTS_EXCEEDED'))).toBe(true);
    expect(isLoginStepOver(failure('LOGIN_STEP_EXPIRED'))).toBe(true);
  });
});
