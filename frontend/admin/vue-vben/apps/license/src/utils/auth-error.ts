import { $t, $te } from '#/locales';

/** 当前在做哪一步；后端对账号、动态码、邮箱验证码错误都回 UNAUTHENTICATED。 */
export type AuthStep = 'account' | 'email' | 'emailCode' | 'totp';

export function authErrorMessage(error: unknown, step: AuthStep): string {
  const reason = error instanceof Error ? error.message : '';
  if (reason === 'UNAUTHENTICATED') return $t(`seller.authError.${step}`);
  const key = `seller.authError.${reason}`;
  return reason && $te(key) ? $t(key) : $t('seller.failed');
}
