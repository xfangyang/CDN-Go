<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnAdminBalanceTxn } from '#/api/composables/finance';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchFinanceLedger } from '#/api/composables/finance';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';
import { fetchOrderOptions, fetchOwnerOptions } from '#/utils/owner-options';

import BalanceDrawer from './balance-drawer.vue';
import {
  displayFinanceAmount,
  financeLabel,
  financeLedgerTypeOptions,
  reportFinanceError,
} from './display';

type Row = { id: string } & CdnAdminBalanceTxn;
const { hasAccessByCodes } = useAccess();
const canAdjust = hasAccessByCodes(['cdn:finance:adjust']);
const gridOptions: VxeGridProps<Row> = {
  columns: [
    { field: 'id', minWidth: 100, title: $t('cdn.id') },
    { field: 'userId', minWidth: 110, title: $t('finance.customer') },
    {
      field: 'transaction.type',
      formatter: ({ cellValue }) => financeLabel(cellValue),
      minWidth: 135,
      title: $t('finance.type'),
    },
    {
      align: 'right',
      field: 'transaction.amount',
      formatter: ({ cellValue }) => displayFinanceAmount(cellValue),
      minWidth: 175,
      title: $t('finance.ledgerAmount'),
    },
    {
      field: 'transaction.orderId',
      minWidth: 130,
      title: $t('finance.orderId'),
    },
    { field: 'operatorId', minWidth: 115, title: $t('finance.operatorId') },
    { field: 'remark', minWidth: 165, title: $t('finance.reason') },
    {
      field: 'transaction.createdAt',
      formatter: 'formatDateTime',
      minWidth: 180,
      title: $t('finance.createdAt'),
    },
    {
      field: 'action',
      fixed: 'right',
      showOverflow: false,
      slots: { default: 'action' },
      title: $t('cdn.actions'),
      width: canAdjust ? 185 : 120,
    },
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          const result = await fetchFinanceLedger(
            new PaginationQuery({
              formValues: {
                orderId: values.orderId?.trim(),
                type__eq: values.type,
                userId: values.userId?.trim(),
              },
              orderBy: ['-id'],
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          );
          return {
            ...result,
            items: result.items?.flatMap((item) =>
              item.transaction?.id
                ? [{ ...item, id: item.transaction.id }]
                : [],
            ),
          };
        } catch (error) {
          throw new Error(reportFinanceError(error, 'finance.loadFailed'));
        }
      },
    },
  },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        component: 'CdnEntitySelect',
        componentProps: { load: fetchOwnerOptions },
        fieldName: 'userId',
        label: $t('finance.customer'),
      },
      {
        component: 'CdnEntitySelect',
        componentProps: { load: fetchOrderOptions },
        fieldName: 'orderId',
        label: $t('finance.orderId'),
      },
      {
        component: 'Select',
        componentProps: {
          allowClear: true,
          options: financeLedgerTypeOptions(),
        },
        fieldName: 'type',
        label: $t('finance.type'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({ connectedComponent: BalanceDrawer });

function open(adjust: boolean, userId?: string) {
  drawer.setData({ adjust, userId });
  drawer.open();
}
</script>

<template>
  <Grid data-testid="finance-ledger-grid">
    <template #toolbar-tools>
      <a-button data-testid="finance-balance-lookup" @click="open(false)">
        {{ $t('finance.lookupBalance') }}
      </a-button>
      <a-button
        v-if="canAdjust"
        type="primary"
        data-testid="finance-adjust-create"
        @click="open(true)"
      >
        {{ $t('finance.adjustBalance') }}
      </a-button>
    </template>
    <template #action="{ row }">
      <a-space :size="0">
        <a-button type="link" @click="open(false, row.userId)">
          {{ $t('finance.lookupBalance') }}
        </a-button>
        <a-button v-if="canAdjust" type="link" @click="open(true, row.userId)">
          {{ $t('finance.adjustBalance') }}
        </a-button>
      </a-space>
    </template>
  </Grid>
  <Drawer @saved="grid.reload()" />
</template>
