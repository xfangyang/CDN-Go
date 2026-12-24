import { $t, $te } from '#/locales';
import { getDefaultErrorMsg } from '#/transport/rest/utils';

/** 后端给了已翻译的原因就显示原因，否则用页面自己的兜底文字。 */
export function reasonMessage(error: unknown, fallback: string): string {
  const key = `ui.request.reason.${getDefaultErrorMsg(error)}`;
  return $te(key) ? $t(key) : fallback;
}
