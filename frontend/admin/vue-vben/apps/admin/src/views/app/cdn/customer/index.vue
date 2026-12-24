<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnCustomer } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  customerStatusColor,
  customerStatusName,
  customerStatusOptions,
  fetchCdnCustomers,
  PaginationQuery,
  useUpdateCdnCustomer,
} from '#/api';
import { $t } from '#/locales';
import { fetchUserGroupOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import CustomerDrawer from './customer-drawer.vue';

const error = ref('');
const update = useUpdateCdnCustomer();
const gridOptions: VxeGridProps<CdnCustomer> = {
  height: 'auto',
  pagerConfig: {},
  rowConfig: { isHover: true },
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchCdnCustomers(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value =
            error_ instanceof Error ? error_.message : $t('cdn.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), width: 70 },
    { field: 'userId', title: $t('cdn.accountUserId'), width: 100 },
    { field: 'username', title: $t('cdn.username'), minWidth: 120 },
    { field: 'nickname', title: $t('cdn.nickname'), minWidth: 100 },
    { field: 'email', title: $t('cdn.email'), minWidth: 180 },
    {
      field: 'emailVerified',
      title: $t('cdn.verification'),
      slots: { default: 'verified' },
    },
    { field: 'userGroupId', title: $t('cdn.group'), width: 90 },
    { field: 'status', title: $t('cdn.status'), slots: { default: 'status' } },
    {
      field: 'createdAt',
      title: $t('cdn.created'),
      formatter: 'formatDateTime',
      minWidth: 180,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 170,
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      { fieldName: 'username', component: 'Input', label: $t('cdn.username') },
      { fieldName: 'email', component: 'Input', label: $t('cdn.email') },
      {
        fieldName: 'userGroupId',
        componentProps: { load: fetchUserGroupOptions },
        component: 'CdnEntitySelect',
        label: $t('cdn.group'),
      },
      {
        fieldName: 'status',
        component: 'Select',
        label: $t('cdn.status'),
        componentProps: { options: customerStatusOptions, allowClear: true },
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: CustomerDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnCustomer) {
  drawer.setData({ create: !row, row });
  drawer.open();
}
async function toggle(row: CdnCustomer) {
  if (!row.id || !row.revision) return;
  try {
    await update.mutateAsync({
      id: row.id,
      revision: row.revision,
      values: {
        status:
          row.status === 'CUSTOMER_STATUS_DISABLED'
            ? 'CUSTOMER_STATUS_ACTIVE'
            : 'CUSTOMER_STATUS_DISABLED',
      },
    });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  }
}
</script>

<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="customers-error"
    >
      <template #action>
        <a-button data-testid="customers-retry" @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>

    <Grid :table-title="$t('cdn.customers')" data-testid="customers-grid">
      <template #toolbar-tools>
        <a-button
          type="primary"
          v-access:code="['sys:platform_admin', 'cdn:customer:manage']"
          data-testid="customer-create"
          @click="edit()"
        >
          {{ $t('cdn.createCustomer') }}
        </a-button>
      </template>

      <template #verified="{ row }">
        <a-tag>
          {{ $t(row.emailVerified ? 'cdn.verified' : 'cdn.unverified') }}
        </a-tag>
      </template>

      <template #status="{ row }">
        <a-tag :color="customerStatusColor(row.status)">
          {{ customerStatusName(row.status) }}
        </a-tag>
      </template>

      <template #action="{ row }">
        <a-button
          type="link"
          v-access:code="['sys:platform_admin', 'cdn:customer:manage']"
          data-testid="customer-edit"
          @click="edit(row)"
        >
          {{ $t('cdn.edit') }}
        </a-button>

        <a-popconfirm :title="$t('cdn.revokeWarning')" @confirm="toggle(row)">
          <a-button
            type="link"
            v-access:code="['sys:platform_admin', 'cdn:customer:manage']"
            data-testid="customer-toggle"
          >
            {{
              $t(
                row.status === 'CUSTOMER_STATUS_DISABLED'
                  ? 'cdn.enable'
                  : 'cdn.disable',
              )
            }}
          </a-button>
        </a-popconfirm>
      </template>
    </Grid>

    <Drawer />
  </Page>
</template>
