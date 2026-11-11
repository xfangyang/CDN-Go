import type {
  CdnUpgradePackType,
  EntitlementPack,
  SoldEntitlementPack,
} from '#/api/composables/package-entitlements';

import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

export const upgradePackTypes = [
  'UPGRADE_PACK_TYPE_TRAFFIC',
  'UPGRADE_PACK_TYPE_DOMAIN',
  'UPGRADE_PACK_TYPE_ROOT_DOMAIN',
  'UPGRADE_PACK_TYPE_NONSTD_PORT',
  'UPGRADE_PACK_TYPE_STREAM_PORT',
  'UPGRADE_PACK_TYPE_CUSTOM_CC',
] satisfies CdnUpgradePackType[];

export function upgradeTypeLabel(value?: CdnUpgradePackType) {
  const type = upgradePackTypes.find((type) => type === value);
  return $t(`upgradePack.types.${type ?? 'UPGRADE_PACK_TYPE_UNSPECIFIED'}`);
}

export function formatUpgradeQuantity(
  row: EntitlementPack | SoldEntitlementPack,
) {
  if (!('quantity' in row) || !row.quantity) return '';
  return row.type === 'UPGRADE_PACK_TYPE_TRAFFIC'
    ? `${row.quantity} B`
    : row.quantity;
}

const errorMessages = {
  PACKAGE_ENTITLEMENTS_ERROR_REASON_CONFLICT_REVISION:
    'ui.request.reason.CONFLICT_REVISION',
  PACKAGE_ENTITLEMENTS_ERROR_REASON_INVALID_PLAN: 'upgradePack.invalidPlan',
  PACKAGE_ENTITLEMENTS_ERROR_REASON_INVALID_PRICE: 'upgradePack.invalidPrice',
  PACKAGE_ENTITLEMENTS_ERROR_REASON_INVALID_REQUEST:
    'upgradePack.invalidFields',
  PACKAGE_ENTITLEMENTS_ERROR_REASON_NOT_FOUND: 'upgradePack.packNotFound',
} as const;

export function reportPackError(error: unknown, fallback: string) {
  const reason =
    error && typeof error === 'object' && 'reason' in error ? error.reason : '';
  if (typeof reason === 'string' && Object.hasOwn(errorMessages, reason)) {
    console.error(safeCdnRequestError(error), reason);
    return $t(errorMessages[reason as keyof typeof errorMessages]);
  }
  console.error(safeCdnRequestError(error));
  return fallback;
}
