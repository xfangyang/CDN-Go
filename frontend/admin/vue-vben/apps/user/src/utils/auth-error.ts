import { $t, $te } from '#/locales';
import { UserApiError } from '#/transport/rest/client';

/** 登录、注册、找回密码失败显示的文字：按后端给的原因翻译。 */
export function authErrorMessage(error: unknown): string {
  if (!(error instanceof UserApiError)) return $t('account.failed');
  // 密码规则的说明里带有当前配置的最小长度，直接用后端给的中文。
  if (error.reason === 'WEAK_PASSWORD') return error.message;
  const key = `account.authError.${error.reason}`;
  if (error.reason && $te(key)) return $t(key);
  // 其他原因：后端写了中文说明就用它；笼统的“请求参数无效”对使用者没有帮助。
  return error.reason !== 'BAD_REQUEST' && /\p{Script=Han}/u.test(error.message)
    ? error.message
    : $t('account.failed');
}
