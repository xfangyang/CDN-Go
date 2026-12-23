import { $t, $te } from '#/locales';
import { getLocalizedErrorMsg } from '#/transport/rest/utils';

interface RequestFailure {
  isAxiosError?: boolean;
  response?: { data?: { message?: string; reason?: string } };
}

/** 登录相关失败显示的文字：按后端给的原因翻译，不显示底层请求错误。 */
export function authErrorMessage(error: unknown, fallback: string): string {
  const failure = (error ?? {}) as RequestFailure;
  const data = failure.response?.data;
  // 密码规则的说明里带有当前配置的最小长度，直接用后端给的中文。
  if (data?.reason === 'WEAK_PASSWORD' && data.message) return data.message;
  if (failure.isAxiosError || data?.reason) {
    return getLocalizedErrorMsg(error, $t, $te);
  }
  return error instanceof Error ? error.message : fallback;
}

/** 当前这一步登录已经作废，只能从账号密码重新开始。 */
export function isLoginStepOver(error: unknown): boolean {
  const reason = (error as null | RequestFailure)?.response?.data?.reason;
  return reason === 'LOGIN_STEP_EXPIRED' || reason === 'MFA_ATTEMPTS_EXCEEDED';
}
