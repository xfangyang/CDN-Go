<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { UserFinanceOrder } from '#/api';

import { onBeforeUnmount, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchUserFinanceOrders,
  formatUserFinanceMoney,
  PaginationQuery,
  rechargeOrderType,
  userFinanceErrorMessage,
  userFinanceLabel,
  userFinanceOrderOptions,
  userFinanceStatusColor,
  useUserDates,
} from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

import OrderDetail from './order-detail.vue';

const props = defineProps<{ rechargesOnly?: boolean }>();
const auth = useUserAuth();
const dates = useUserDates();
const options = userFinanceOrderOptions(!!props.rechargesOnly);
const [Detail, drawer] = useVbenDrawer({ connectedComponent: OrderDetail });
let active = true;

onBeforeUnmount(() => {
  active = false;
});
watch(
  () => auth.sessionVersion,
  () => drawer.setState?.({ isOpen: false }),
  { flush: 'sync' },
);

const filters: VbenFormSchema[] = [
  {
    component: 'Input',
    fieldName: 'orderNo',
    label: $t('finance.orderNo'),
  },
  {
    component: 'Select',
    componentProps: { allowClear: true, options: options.statuses },
    fieldName: 'status',
    label: $t('finance.status'),
  },
];
if (!props.rechargesOnly) {
  filters.push({
    component: 'Select',
    componentProps: { allowClear: true, options: options.types },
    fieldName: 'type',
    label: $t('finance.type'),
  });
}

const gridOptions: VxeGridProps<UserFinanceOrder> = {
  columns: [
    { field: 'orderNo', minWidth: 210, title: $t('finance.orderNo') },
    ...(props.rechargesOnly
      ? []
      : [
          {
            field: 'type',
            minWidth: 125,
            slots: { default: 'type' },
            title: $t('finance.type'),
          },
        ]),
    {
      field: 'status',
      minWidth: 135,
      slots: { default: 'status' },
      title: $t('finance.status'),
    },
    {
      align: 'right',
      field: 'payableAmount',
      minWidth: 145,
      slots: { default: 'payable' },
      title: $t('finance.payableAmount'),
    },
    {
      align: 'right',
      field: 'receivedAmount',
      minWidth: 145,
      slots: { default: 'received' },
      title: $t('finance.receivedAmount'),
    },
    {
      field: 'createdAt',
      formatter: ({ cellValue }) => dates.format(cellValue),
      minWidth: 172,
      title: $t('finance.createdAt'),
    },
    {
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      title: $t('finance.actions'),
      width: 110,
    },
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        const version = auth.sessionVersion;
        try {
          const result = await fetchUserFinanceOrders(
            new PaginationQuery({
              formValues: {
                orderNo: values.orderNo?.trim(),
                status__eq: values.status,
                type__eq: props.rechargesOnly ? rechargeOrderType : values.type,
              },
              orderBy: ['-id'],
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          );
          if (!active || version !== auth.sessionVersion) {
            throw new Error('SESSION_CHANGED');
          }
          return result;
        } catch (error) {
          throw new Error(
            userFinanceErrorMessage(error, 'finance.ordersFailed'),
            {
              cause: error,
            },
          );
        }
      },
    },
  },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
};
const [Grid, grid] = useVbenVxeGrid({
  formOptions: { schema: filters },
  gridOptions,
});

function open(id: string) {
  drawer.setData({ id });
  drawer.open();
}

function reload() {
  return grid.reload();
}

defineExpose({ open, reload });
</script>

<template>
  <div class="flex min-h-[25rem] flex-1 flex-col">
    <a-alert
      v-if="dates.error.value"
      class="mb-3"
      type="warning"
      :message="$t('finance.timeZoneFailed')"
    >
      <template #action>
        <a-button @click="dates.refetch()">
          {{ $t('finance.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid
      v-if="auth.token"
      :key="auth.sessionVersion"
      :data-testid="rechargesOnly ? 'user-recharge-grid' : 'user-orders-grid'"
      :table-title="rechargesOnly ? $t('finance.rechargeHistory') : undefined"
    >
      <template #type="{ row }">{{ userFinanceLabel(row.type) }}</template>
      <template #status="{ row }">
        <a-tag :color="userFinanceStatusColor(row.status)">
          {{ userFinanceLabel(row.status) }}
        </a-tag>
      </template>
      <template #payable="{ row }">
        <span
          :title="formatUserFinanceMoney(row.payableAmount, row.currency, 6)"
        >
          {{ formatUserFinanceMoney(row.payableAmount, row.currency) }}
        </span>
      </template>
      <template #received="{ row }">
        <span
          :title="formatUserFinanceMoney(row.receivedAmount, row.currency, 6)"
        >
          {{ formatUserFinanceMoney(row.receivedAmount, row.currency) }}
        </span>
      </template>
      <template #action="{ row }">
        <a-button
          data-testid="user-finance-open-order"
          type="link"
          @click="open(row.id)"
        >
          {{ $t('finance.detail') }}
        </a-button>
      </template>
    </Grid>
    <Detail :key="auth.sessionVersion" @changed="reload()" />
  </div>
</template>
