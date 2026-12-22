import type { VxeGridProps } from '#/adapter/vxe-table';

import { $t } from '#/locales';

export type GridColumn = NonNullable<VxeGridProps['columns']>[number];

// 各字段的最小列宽；没列出的用默认值。 / Minimum column widths by field.
const widths: Record<string, number> = {
  accountId: 100,
  address: 320,
  amountDue: 150,
  attempts: 90,
  bindingGeneration: 100,
  bound: 80,
  boundIp: 140,
  code: 240,
  createdAt: 170,
  currency: 80,
  customerId: 100,
  deploymentId: 300,
  details: 360,
  durationDays: 100,
  email: 200,
  enabled: 80,
  expiresAt: 170,
  graceDays: 100,
  id: 80,
  kind: 90,
  licenseId: 100,
  network: 90,
  nextAttemptAt: 170,
  nodeCount: 90,
  nodeLimit: 100,
  number: 200,
  offlineLeaseHours: 130,
  publishedAt: 170,
  revision: 80,
  siteCount: 90,
  status: 100,
  templateId: 100,
  transactionHash: 320,
  validFrom: 170,
  walletAddress: 320,
};

export function columnWidth(field: string) {
  return widths[field] ?? 140;
}

/**
 * 操作列固定在右侧，横向滚动时不会跑出屏幕。手机上固定列会盖住整张表，所以不固定。
 * Actions stay on screen, except on phones where a fixed column covers the table.
 */
export function actionColumn(width: number) {
  return {
    field: 'operations',
    title: $t('seller.actions'),
    fixed: window.innerWidth < 760 ? undefined : ('right' as const),
    width,
    slots: { default: 'actions' },
  };
}
