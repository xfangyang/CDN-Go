<script setup lang="ts">
import type { StoreOrder } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCustomerOptions,
  PaginationQuery,
  sellerApi,
  useSellerAuth,
} from '#/api';
import PageHeader from '#/components/ui/page-header.vue';
import StatusChip from '#/components/ui/status-chip.vue';
import { $t } from '#/locales';

import { actionColumn, columnWidth } from '../columns';
import { formatCell, orderStatuses } from './format';

const auth = useSellerAuth();
const selected = ref<StoreOrder>();
const error = ref(false);
const empty = ref(false);
const fields = [
  'id',
  'number',
  'customerId',
  'kind',
  'status',
  'amountDue',
  'transactionHash',
  'licenseId',
  'createdAt',
];
const [Grid, grid] = useVbenVxeGrid({
  formOptions: {
    showCollapseButton: false,
    schema: [
      {
        fieldName: 'customerId',
        component: 'EntitySelect',
        componentProps: { load: fetchCustomerOptions },
        label: $t('seller.pickCustomer'),
      },
      {
        fieldName: 'status',
        component: 'Select',
        label: $t('seller.status'),
        componentProps: {
          allowClear: true,
          options: orderStatuses.map((value) => ({
            value,
            label: $t(`store.status_${value}`),
          })),
        },
      },
    ],
  },
  gridOptions: {
    pagerConfig: { pageSize: 10 },
    columns: [
      ...fields.map((field) => ({
        field,
        title: $t(`store.${field}`),
        minWidth: columnWidth(field),
        formatter: field.endsWith('At')
          ? 'formatDateTime'
          : ({ cellValue }: { cellValue: unknown }) =>
              formatCell(field, cellValue),
        ...(field === 'status' ? { slots: { default: 'status' } } : {}),
      })),
      actionColumn(120),
    ],
    proxyConfig: {
      ajax: {
        query: async (
          { page }: { page: { currentPage: number; pageSize: number } },
          values: Record<string, unknown>,
        ) => {
          error.value = false;
          try {
            const result = await sellerApi.orderService.List(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                formValues: values,
                orderBy: ['-id'],
              }).toRawParams(),
            );
            empty.value = !result.items?.length;
            return result;
          } catch (error_) {
            console.error('[SellerOrders]', error_);
            error.value = true;
            throw error_;
          }
        },
      },
    },
  },
});
const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    { fieldName: 'approve', component: 'Switch', label: $t('store.approve') },
    {
      fieldName: 'transactionHash',
      component: 'Input',
      label: $t('store.transactionHash'),
      componentProps: { 'data-testid': 'review-hash' },
    },
    {
      fieldName: 'amountReceived',
      component: 'Input',
      label: $t('store.amountReceived'),
      componentProps: { 'data-testid': 'review-amount' },
    },
    {
      fieldName: 'reason',
      component: 'Textarea',
      label: $t('seller.reason'),
      componentProps: { 'data-testid': 'review-reason' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  title: $t('store.review'),
  confirmText: $t('seller.confirm'),
  onConfirm: async () => {
    const validation = await form.validate();
    if (!validation.valid || !selected.value?.id) return;
    drawer.setState({ confirmLoading: true });
    try {
      const v = await form.getValues();
      await sellerApi.orderService.Review({
        id: selected.value.id,
        approve: v.approve,
        transactionHash: v.transactionHash,
        amountReceived: v.amountReceived,
        reason: v.reason,
      });
      await drawer.close();
      await grid.reload();
      notification.success({ message: $t('seller.success') });
    } catch (error_) {
      console.error('[OrderReview]', error_);
      notification.error({ message: $t('seller.failed') });
    } finally {
      drawer.setState({ confirmLoading: false });
    }
  },
});
async function review(row: StoreOrder) {
  selected.value = row;
  drawer.open();
  await form.resetForm();
  await form.setValues({
    approve: true,
    transactionHash: row.transactionHash,
    amountReceived: row.amountDue,
    reason: '',
  });
}
</script>
<template>
  <Page auto-content-height>
    <div data-testid="seller-orders">
      <PageHeader :title="$t('seller.orders')" :note="$t('seller.note_orders')">
        <a-button data-testid="seller-refresh" @click="grid.reload()">
          {{ $t('seller.refresh') }}
        </a-button>
      </PageHeader>
      <div class="lc-sheet">
        <a-alert
          v-if="error"
          type="error"
          :message="$t('seller.failed')"
          data-testid="seller-error"
        >
          <template #action>
            <a-button @click="grid.reload()">
              {{ $t('seller.retry') }}
            </a-button>
          </template>
        </a-alert>
        <Grid>
          <template #empty>
            <a-empty
              v-if="empty && !error"
              :description="$t('seller.empty')"
              data-testid="seller-empty"
            />
          </template>
          <template #status="{ row }">
            <StatusChip
              :value="row.status"
              :label="formatCell('status', row.status)"
            />
          </template>
          <template #actions="{ row }">
            <a-popconfirm
              :ok-text="$t('seller.confirm')"
              :cancel-text="$t('seller.cancel')"
              v-if="
                row.status === 'PENDING_REVIEW' &&
                auth.can('cdn:license_order:review')
              "
              :title="$t('store.reviewWarning')"
              @confirm="review(row)"
            >
              <a-button
                class="lc-row-action"
                size="small"
                :data-testid="`review-order-${row.id}`"
              >
                {{ $t('store.review') }}
              </a-button>
            </a-popconfirm>
          </template>
        </Grid>
      </div>
    </div>
    <Drawer>
      <a-alert
        type="warning"
        :message="$t('store.reviewWarning')"
        class="mb-4"
      />
      <dl class="lc-facts">
        <template
          v-for="field in [
            'number',
            'customerId',
            'kind',
            'nodeLimit',
            'durationDays',
            'features',
            'currency',
            'network',
            'walletAddress',
            'amountDue',
            'transactionHash',
          ]"
          :key="field"
        >
          <dt>{{ $t(`store.${field}`) }}</dt>
          <dd>
            {{ formatCell(field, selected?.[field as keyof StoreOrder]) }}
          </dd>
        </template>
      </dl>
      <Form />
    </Drawer>
  </Page>
</template>
