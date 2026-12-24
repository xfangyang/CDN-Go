<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnReceivable } from '#/api';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchReceivables, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';

import { displayFinanceAmount, reportFinanceError } from './display';
import ReceivableDrawer from './receivable-drawer.vue';

const { hasAccessByCodes } = useAccess();
const canManage = hasAccessByCodes(['cdn:finance:manage']);
const gridOptions: VxeGridProps<CdnReceivable> = {
  columns: [
    { field: 'id', minWidth: 90, title: $t('cdn.id') },
    { field: 'userId', minWidth: 110, title: $t('finance.customer') },
    {
      align: 'right',
      field: 'amount',
      formatter: ({ cellValue }) => displayFinanceAmount(cellValue),
      minWidth: 150,
      title: $t('finance.receivable.amount'),
    },
    {
      field: 'dueAt',
      formatter: 'formatDateTime',
      minWidth: 175,
      title: $t('finance.receivable.dueAt'),
    },
    {
      field: 'status',
      minWidth: 110,
      slots: { default: 'status' },
      title: $t('cdn.status'),
    },
    {
      field: 'settledAt',
      formatter: 'formatDateTime',
      minWidth: 175,
      title: $t('finance.receivable.settledAt'),
    },
    {
      field: 'action',
      fixed: 'right',
      showOverflow: false,
      slots: { default: 'action' },
      title: $t('cdn.actions'),
      width: canManage ? 170 : 100,
    },
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          return await fetchReceivables(
            new PaginationQuery({
              formValues: { userId__eq: values.userId?.trim() },
              orderBy: ['-id'],
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          );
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
  formOptions: {
    schema: [
      {
        component: 'CdnEntitySelect',
        componentProps: {
          load: fetchOwnerOptions,
          'data-testid': 'finance-receivable-filter-user',
        },
        fieldName: 'userId',
        label: $t('finance.customer'),
      },
    ],
  },
  gridOptions,
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: ReceivableDrawer,
});

function open(mode: 'create' | 'detail' | 'settle', record?: CdnReceivable) {
  drawer.setData({ mode, record });
  drawer.open();
}
</script>

<template>
  <Grid data-testid="finance-receivable-grid">
    <template #toolbar-tools>
      <a-button
        v-if="canManage"
        data-testid="finance-receivable-create"
        type="primary"
        @click="open('create')"
      >
        {{ $t('finance.receivable.create') }}
      </a-button>
    </template>
    <template #status="{ row }">
      <a-tag :color="row.settledAt ? 'green' : 'default'">
        {{
          $t(
            row.settledAt
              ? 'finance.receivable.settled'
              : 'finance.receivable.outstanding',
          )
        }}
      </a-tag>
    </template>
    <template #action="{ row }">
      <a-space :size="0">
        <a-button
          data-testid="finance-receivable-detail"
          type="link"
          @click="open('detail', row)"
        >
          {{ $t('finance.receivable.detail') }}
        </a-button>
        <a-button
          v-if="canManage && !row.settledAt"
          data-testid="finance-receivable-settle"
          type="link"
          @click="open('settle', row)"
        >
          {{ $t('finance.receivable.settle') }}
        </a-button>
      </a-space>
    </template>
  </Grid>
  <Drawer @saved="grid.reload()" />
</template>
