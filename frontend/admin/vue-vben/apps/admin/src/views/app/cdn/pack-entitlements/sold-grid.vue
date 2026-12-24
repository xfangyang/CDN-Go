<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type {
  PackKind,
  SoldEntitlementPack,
} from '#/api/composables/package-entitlements';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchSoldEntitlementPacks } from '#/api/composables/package-entitlements';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';
import {
  fetchOwnerOptions,
  fetchUserPackageOptions,
} from '#/utils/owner-options';

import {
  formatUpgradeQuantity,
  reportPackError,
  upgradeTypeLabel,
} from './pack-display';
import { formatPackTime } from './pack-fields';

const { kind } = defineProps<{ kind: PackKind }>();
const isUpgrade = kind === 'upgradePack';
const gridOptions: VxeGridProps<SoldEntitlementPack> = {
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          return await fetchSoldEntitlementPacks(
            kind,
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: {
                userId: values.userId?.trim(),
                userPackageId: values.userPackageId?.trim(),
              },
              orderBy: ['id'],
            }),
          );
        } catch (error) {
          throw new Error(reportPackError(error, $t(`${kind}.loadSoldFailed`)));
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), minWidth: 100 },
    { field: 'name', title: $t('upgradePack.purchasedName'), minWidth: 160 },
    { field: 'userId', title: $t('upgradePack.userId'), minWidth: 120 },
    {
      field: 'userPackageId',
      title: $t('upgradePack.userPackageId'),
      minWidth: 145,
    },
    {
      field: isUpgrade ? 'upgradePackId' : 'trafficPackId',
      title: $t('upgradePack.catalogId'),
      minWidth: 130,
    },
    { field: 'orderId', title: $t('upgradePack.orderId'), minWidth: 125 },
    ...(isUpgrade
      ? [
          {
            field: 'type',
            title: $t('upgradePack.type'),
            formatter: ({
              cellValue,
            }: {
              cellValue: Parameters<typeof upgradeTypeLabel>[0];
            }) => upgradeTypeLabel(cellValue),
            minWidth: 150,
          },
          {
            field: 'quantity',
            title: $t('upgradePack.quantity'),
            formatter: ({ row }: { row: SoldEntitlementPack }) =>
              formatUpgradeQuantity(row),
            minWidth: 165,
          },
        ]
      : [
          {
            field: 'trafficBytes',
            title: $t('trafficPack.trafficBytes'),
            minWidth: 180,
          },
          {
            field: 'remainingBytes',
            title: $t('trafficPack.remainingBytes'),
            formatter: ({ cellValue }: { cellValue?: string }) =>
              cellValue ?? '0',
            minWidth: 180,
          },
        ]),
    {
      field: 'purchasedAt',
      title: $t('upgradePack.purchasedAt'),
      formatter: ({ cellValue }) => formatPackTime(cellValue),
      minWidth: 220,
    },
    {
      field: 'expiresAt',
      title: $t(`${kind}.expiresAt`),
      formatter: ({ cellValue }) => formatPackTime(cellValue),
      minWidth: 220,
    },
  ],
};
const [Grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        component: 'CdnEntitySelect',
        fieldName: 'userId',
        label: $t('upgradePack.userId'),
        componentProps: { load: fetchOwnerOptions },
      },
      {
        component: 'CdnEntitySelect',
        fieldName: 'userPackageId',
        label: $t('upgradePack.userPackageId'),
        componentProps: { load: fetchUserPackageOptions },
      },
    ],
  },
});
</script>

<template>
  <Grid :data-testid="`${kind}-sold-grid`" />
</template>
