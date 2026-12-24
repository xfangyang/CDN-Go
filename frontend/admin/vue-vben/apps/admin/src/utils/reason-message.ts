import { $t, $te } from '#/locales';

interface RequestFailure {
  reason?: string;
  response?: { data?: { reason?: string } };
}

/** 后端给了已翻译的原因就显示原因，否则用页面自己的兜底文字。 */
export function reasonMessage(error: unknown, fallback: string): string {
  // 请求层抛出的错误带着后端返回体的字段（reason 在第一层）；未经它处理的是原始请求错误。
  const failure = (error ?? {}) as RequestFailure;
  const reason = failure.reason ?? failure.response?.data?.reason;
  const key = `ui.request.reason.${reason}`;
  return reason && $te(key) ? $t(key) : fallback;
}
