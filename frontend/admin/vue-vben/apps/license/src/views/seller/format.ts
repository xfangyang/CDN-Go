import { formatDateTime } from '@vben/utils';

import { $t } from '#/locales';

const flags = new Set([
  'bound',
  'enabled',
  'mustChangePassword',
  'totpConfigured',
  'totpEnabled',
]);
const licenseStatuses: Record<string, string> = {
  LICENSE_STATUS_ACTIVE: 'seller.active',
  LICENSE_STATUS_REVOKED: 'seller.revoked',
  LICENSE_STATUS_SUSPENDED: 'seller.suspended',
};
// 订单状态与邮件投递状态。 / Order and mail delivery states.
export const orderStatuses = [
  'AWAITING_TRANSFER',
  'PENDING_REVIEW',
  'APPROVED',
  'REJECTED',
  'CANCELLED',
];
const statuses = new Set([
  'FAILED',
  'PENDING',
  'RETRY',
  'RUNNING',
  'SUCCEEDED',
  ...orderStatuses,
]);
const kinds = new Set(['PURCHASE', 'RENEWAL']);
// 校验事件结果码；未登记的保持原文。 / Unknown check results stay as received.
const results = new Set([
  'EXPIRED',
  'HTTPS_REQUIRED',
  'INVALID_REQUEST',
  'IP_MISMATCH',
  'MACHINE_MISMATCH',
  'REVOKED',
  'SUSPENDED',
  'UNAVAILABLE',
]);
// 变更日志动作名；未登记的动作保持原文，便于排查。
const actions = new Set([
  'account:save',
  'account:setup',
  'binding:change-ip',
  'binding:clear-machine',
  'customer:create',
  'customer:update',
  'license:activation-code',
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
  'store:link-customer',
  'store:package',
  'store:settings',
  'store:test-mail',
  'store:wallet',
  'template:create',
  'template:update',
]);
const detailKeys = new Set([
  'account_id',
  'after_generation',
  'after_node_limit',
  'after_status',
  'before_generation',
  'before_node_limit',
  'before_status',
  'binding_id',
  'channel',
  'expires_at',
  'id',
  'order_id',
  'previous_customer_id',
  'purpose',
  'signing_key_id',
  'smtp_password_changed',
  'status',
  'store_account_id',
  'target_ip',
  'template_id',
  'version',
]);
// 编号为 0 表示没有关联对象。 / Zero means no related record.
const optionalIds = new Set(['actorId', 'customerId', 'licenseId']);

function word(field: string, value: unknown): string {
  const text = String(value ?? '');
  const license = licenseStatuses[text];
  if (license) return $t(license);
  if (field.endsWith('status') && statuses.has(text)) {
    return $t(`store.status_${text}`);
  }
  if (field === 'purpose' && (text === 'INITIAL' || text === 'REBIND')) {
    return $t(`seller.purpose_${text}`);
  }
  if (field === 'expires_at' && text) return formatDateTime(text);
  if (field === 'kind' && kinds.has(text)) return $t(`store.kind_${text}`);
  if (field === 'smtp_password_changed') {
    return $t(text === 'true' ? 'seller.yes' : 'seller.no');
  }
  return text;
}

/** Turns internal values into words for tables and detail panels. */
export function formatCell(field: string, value: unknown): string {
  // 接口省略 false，空值就是“否”。 / The API omits false.
  if (flags.has(field)) return $t(value ? 'seller.yes' : 'seller.no');
  if (optionalIds.has(field) && String(value) === '0') return '—';
  if (field === 'result' && value === 'OK') return $t('seller.passed');
  if (field === 'result' && results.has(String(value))) {
    return $t(`seller.result_${String(value)}`);
  }
  if (field === 'action' && actions.has(String(value))) {
    return $t(`seller.log_${String(value).replaceAll(/[:-]/g, '_')}`);
  }
  if (Array.isArray(value)) return value.join(', ');
  if (field === 'details' && value && typeof value === 'object') {
    return Object.entries(value)
      .map(([name, item]) => {
        const label = detailKeys.has(name) ? $t(`seller.detail_${name}`) : name;
        return `${label}=${word(name, item)}`;
      })
      .join('; ');
  }
  return word(field, value);
}

/** 把编号列表换成名称，查不到的保留编号。 / Names for a list of IDs. */
export function formatIds(value: unknown, names: Record<string, string>) {
  if (!Array.isArray(value)) return '';
  return value.map((id) => names[String(id)] || String(id)).join(', ');
}
