import { $t } from '#/locales';

const flags = new Set([
  'enabled',
  'mustChangePassword',
  'totpConfigured',
  'totpEnabled',
]);
const statuses: Record<string, string> = {
  LICENSE_STATUS_ACTIVE: 'seller.active',
  LICENSE_STATUS_REVOKED: 'seller.revoked',
  LICENSE_STATUS_SUSPENDED: 'seller.suspended',
};
// 变更日志动作名；未登记的动作保持原文，便于排查。
const actions = new Set([
  'account:save',
  'account:setup',
  'customer:create',
  'customer:update',
  'license:create',
  'license:extend',
  'license:node-limit',
  'license:resume',
  'license:revoke',
  'license:suspend',
  'license:unbind',
  'order:cancel',
  'order:create',
  'order:proof',
  'order:review',
  'order:timeout',
  'release:upload',
  'role:save',
  'store:package',
  'store:settings',
  'store:wallet',
  'template:create',
  'template:update',
]);

function word(value: unknown): string {
  const text = String(value ?? '');
  const key = statuses[text];
  return key ? $t(key) : text;
}

/** Turns internal values into words for the seller tables. */
export function formatCell(field: string, value: unknown): string {
  // 接口省略 false，空值就是“否”。 / The API omits false.
  if (flags.has(field)) return $t(value ? 'seller.yes' : 'seller.no');
  if (field === 'result' && value === 'OK') return $t('seller.passed');
  if (field === 'action' && actions.has(String(value))) {
    return $t(`seller.log_${String(value).replaceAll(/[:-]/g, '_')}`);
  }
  if (field === 'details' && value && typeof value === 'object') {
    return Object.entries(value)
      .map(([name, item]) => `${name}=${word(item)}`)
      .join('; ');
  }
  return word(value);
}
