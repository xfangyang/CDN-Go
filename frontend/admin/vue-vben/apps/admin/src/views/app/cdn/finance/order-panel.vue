<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnAdminOrder } from '#/api/composables/finance';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';
import { dateInputToUTC, dateUtil } from '@vben/utils';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchFinanceOrders } from '#/api/composables/finance';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';
import { fetchOwnerOptions } from '#/utils/owner-options';

import {
  displayFinanceAmount,
  financeLabel,
  financeOrderTypeOptions,
  financeStatusOptions,
  pendingReview,
  reportFinanceError,
} from './display';
import OrderDrawer from './order-drawer.vue';

const props = defineProps<{ reviewOnly?: boolean }>();
const { hasAccessByCodes } = useAccess();
const canReview = hasAccessByCodes(['cdn:finance:approve']);
type Row = { id: string } & CdnAdminOrder;
const gridOptions: VxeGridProps<Row> = {
  columns: [
    { field: 'order.orderNo', minWidth: 220, title: $t('finance.orderNo') },
    { field: 'userId', minWidth: 100, title: $t('finance.customer') },
    {
      field: 'order.type',
      minWidth: 135,
      slots: { default: 'type' },
      title: $t('finance.type'),
    },
    {
      field: 'order.status',
      minWidth: 140,
      slots: { default: 'status' },
      title: $t('cdn.status'),
    },
    {
      align: 'right',
      field: 'order.payableAmount',
      minWidth: 130,
      slots: { default: 'amount' },
      title: $t('finance.payableAmount'),
    },
    {
      field: 'order.createdAt',
      formatter: 'formatDateTime',
      minWidth: 175,
      title: $t('finance.createdAt'),
    },
    {
      field: 'action',
      fixed: 'right',
      showOverflow: false,
      slots: { default: 'action' },
      title: $t('cdn.actions'),
      width: canReview ? 230 : 105,
    },
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          const response = await fetchFinanceOrders(
            new PaginationQuery({
              formValues: {
                createdAt__gte: values.startDate
                  ? dateInputToUTC(values.startDate)
                  : undefined,
                createdAt__lt: values.endDate
                  ? dateInputToUTC(
                      dateUtil(values.endDate)
                        .add(1, 'day')
                        .format('YYYY-MM-DD'),
                    )
                  : undefined,
                orderNo: values.orderNo?.trim(),
                paymentMethod__eq: values.paymentMethod,
                status__eq: props.reviewOnly ? pendingReview : values.status,
                type__eq: props.reviewOnly
                  ? 'ORDER_TYPE_RECHARGE'
                  : values.type,
                userId: values.userId?.trim(),
              },
              orderBy: ['-id'],
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          );
          return {
            ...response,
            items: response.items?.flatMap((item) =>
              item.order?.id ? [{ ...item, id: item.order.id }] : [],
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
  formOptions: {
    schema: [
      {
        component: 'Input',
        fieldName: 'orderNo',
        label: $t('finance.orderNo'),
      },
      {
        component: 'CdnEntitySelect',
        componentProps: { load: fetchOwnerOptions },
        fieldName: 'userId',
        label: $t('finance.customer'),
      },
      {
        component: 'DatePicker',
        componentProps: { valueFormat: 'YYYY-MM-DD' },
        fieldName: 'startDate',
        label: $t('finance.startDate'),
      },
      {
        component: 'DatePicker',
        componentProps: { valueFormat: 'YYYY-MM-DD' },
        fieldName: 'endDate',
        label: $t('finance.endDate'),
      },
      ...(props.reviewOnly
        ? []
        : [
            {
              component: 'Select' as const,
              componentProps: {
                allowClear: true,
                options: [
                  'ORDER_PAYMENT_METHOD_USDT_TRANSFER',
                  'ORDER_PAYMENT_METHOD_BALANCE',
                  'ORDER_PAYMENT_METHOD_NONE',
                ].map((value) => ({ label: financeLabel(value), value })),
              },
              fieldName: 'paymentMethod',
              label: $t('finance.paymentMethod'),
            },
            {
              component: 'Select' as const,
              componentProps: {
                allowClear: true,
                options: financeStatusOptions(),
              },
              fieldName: 'status',
              label: $t('cdn.status'),
            },
            {
              component: 'Select' as const,
              componentProps: {
                allowClear: true,
                options: financeOrderTypeOptions(),
              },
              fieldName: 'type',
              label: $t('finance.type'),
            },
          ]),
    ],
  },
  gridOptions,
});
const [Drawer, drawer] = useVbenDrawer({ connectedComponent: OrderDrawer });

function open(id: string, mode: 'approve' | 'detail' | 'reject') {
  drawer.setData({ id, mode });
  drawer.open();
}
</script>

<template>
  <Grid
    :data-testid="reviewOnly ? 'finance-review-grid' : 'finance-order-grid'"
  >
    <template #type="{ row }">{{ financeLabel(row.order.type) }}</template>
    <template #status="{ row }">
      <a-tag>{{ financeLabel(row.order.status) }}</a-tag>
    </template>
    <template #amount="{ row }">
      {{ displayFinanceAmount(row.order.payableAmount) }}
      {{ row.order.currency }}
    </template>
    <template #action="{ row }">
      <a-space :size="0">
        <a-button
          data-testid="finance-order-detail"
          type="link"
          @click="open(row.id, 'detail')"
        >
          {{ $t('finance.detail') }}
        </a-button>
        <template
          v-if="
            canReview &&
            row.order.status === pendingReview &&
            row.order.type === 'ORDER_TYPE_RECHARGE'
          "
        >
          <a-button
            data-testid="finance-approve"
            type="link"
            @click="open(row.id, 'approve')"
          >
            {{ $t('finance.approve') }}
          </a-button>
          <a-button
            danger
            data-testid="finance-reject"
            type="link"
            @click="open(row.id, 'reject')"
          >
            {{ $t('finance.reject') }}
          </a-button>
        </template>
      </a-space>
    </template>
  </Grid>
  <Drawer @saved="grid.reload()" />
</template>
