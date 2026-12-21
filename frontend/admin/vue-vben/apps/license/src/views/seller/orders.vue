<script setup lang="ts">
import type { StoreOrder } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, sellerApi, useSellerAuth } from '#/api';
import { $t } from '#/locales';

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
    schema: [
      {
        fieldName: 'customerId',
        component: 'Input',
        label: $t('seller.customerId'),
      },
      {
        fieldName: 'status',
        component: 'Select',
        label: $t('seller.status'),
        componentProps: {
          allowClear: true,
          options: [
            'AWAITING_TRANSFER',
            'PENDING_REVIEW',
            'APPROVED',
            'REJECTED',
            'CANCELLED',
          ].map((value) => ({ value, label: value })),
        },
      },
    ],
  },
  gridOptions: {
    maxHeight: 640,
    pagerConfig: { pageSize: 10 },
    toolbarConfig: { refresh: true },
    columns: [
      ...fields.map((field) => ({
        field,
        title: $t(`store.${field}`),
        minWidth: 140,
        ...(field.endsWith('At') ? { formatter: 'formatDateTime' } : {}),
      })),
      {
        field: 'operations',
        title: $t('seller.actions'),
        slots: { default: 'actions' },
      },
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
    <a-card :title="$t('seller.orders')" data-testid="seller-orders">
      <a-button data-testid="seller-refresh" @click="grid.reload()">
        {{ $t('seller.refresh') }}
      </a-button>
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
      <a-empty
        v-if="empty && !error"
        :description="$t('seller.empty')"
        data-testid="seller-empty"
      />
      <Grid>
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
            <a-button :data-testid="`review-order-${row.id}`">
              {{ $t('store.review') }}
            </a-button>
          </a-popconfirm>
        </template>
      </Grid>
    </a-card>
    <Drawer>
      <a-alert
        type="warning"
        :message="$t('store.reviewWarning')"
        class="mb-4"
      />
      <a-descriptions :column="1" bordered>
        <a-descriptions-item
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
          :label="$t(`store.${field}`)"
        >
          {{ selected?.[field as keyof StoreOrder] }}
        </a-descriptions-item>
      </a-descriptions>
      <Form />
    </Drawer>
  </Page>
</template>
