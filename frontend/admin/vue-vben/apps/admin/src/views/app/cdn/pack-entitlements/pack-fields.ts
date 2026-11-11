import type {
  PackFields,
  PackKind,
} from '#/api/composables/package-entitlements';

import { formatDateTime } from '@vben/utils';

export function editablePackFields(
  kind: PackKind,
  values: Partial<PackFields> = {},
): Partial<PackFields> {
  const shared = {
    name: values.name?.trim() ?? '',
    // Sort the plan IDs so selection order does not affect the update.
    planIds: [...(values.planIds ?? [])].sort(),
    price: values.price?.trim() ?? '',
  };
  return kind === 'upgradePack'
    ? {
        ...shared,
        quantity: values.quantity?.trim() ?? '',
        type: values.type,
      }
    : {
        ...shared,
        trafficBytes: values.trafficBytes?.trim() ?? '',
        validDays: values.validDays,
      };
}

export function changedPackFields(
  before: Partial<PackFields>,
  after: Partial<PackFields>,
): Partial<PackFields> {
  return Object.fromEntries(
    Object.entries(after).filter(([key, value]) =>
      key === 'planIds'
        ? (before.planIds ?? []).join(',') !== (after.planIds ?? []).join(',')
        : before[key as keyof PackFields] !== value,
    ),
  );
}

export function formatPackPrice(value?: string) {
  if (!value || !/^\d+(?:\.\d+)?$/.test(value)) return '';
  const [integer = '0', fraction = ''] = value.split('.');
  let cents =
    BigInt(integer) * 100n + BigInt(fraction.padEnd(2, '0').slice(0, 2));
  if ((fraction[2] ?? '0') >= '5') cents += 1n;
  return `${cents / 100n}.${(cents % 100n).toString().padStart(2, '0')}`;
}

export function formatPackTime(value?: string) {
  if (!value) return '';
  const time = formatDateTime(value);
  const fraction = /\.\d+(?=Z$)/.exec(value)?.[0] ?? '';
  return time ? `${time}${fraction}` : '';
}
