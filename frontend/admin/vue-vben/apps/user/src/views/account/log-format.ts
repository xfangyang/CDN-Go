// 操作记录返回的是内部值（动作枚举、接口资源名、错误码），显示前换成文字。
// Account logs carry internal values; words are shown instead. An unknown value
// is shown as it came so nothing is hidden.
type Translate = (key: string) => string;

const groups = {
  action: [
    'ASSIGN',
    'CREATE',
    'DELETE',
    'EXPORT',
    'IMPORT',
    'KICKED_OUT',
    'LOGIN',
    'LOGOUT',
    'OTHER',
    'PASSWORD_RESET',
    'READ',
    'SESSION_EXPIRED',
    'UNASSIGN',
    'UPDATE',
  ],
  reason: [
    'BAD_REQUEST',
    'FORBIDDEN',
    'INVALID_CAPTCHA',
    'INVALID_PASSWORD',
    'QUOTA_EXCEEDED',
    'SITE_CERTIFICATE_NOT_READY',
  ],
  resourceType: [
    'cdn_order',
    'myacl',
    'mycertificate',
    'mypackagepurchase',
    'mysite',
  ],
};

export function formatLogValue(
  field: keyof typeof groups,
  value: unknown,
  t: Translate,
): string {
  const text = String(value ?? '');
  return groups[field].includes(text) ? t(`logs.${field}.${text}`) : text;
}
