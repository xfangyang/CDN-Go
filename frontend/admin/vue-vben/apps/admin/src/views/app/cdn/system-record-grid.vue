<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnMessage, CdnNotificationTask } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnMessages,
  fetchCdnNotificationTasks,
  PaginationQuery,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueColumn } from '#/utils/value-label';

import DetailDrawer from './system-detail-drawer.vue';

const props = defineProps<{ kind: 'message' | 'notification' }>();
const error = ref('');
const fields =
  props.kind === 'message'
    ? ['userId', 'userPackageId', 'siteId', 'type']
    : ['userId', 'messageType', 'channel', 'status'];
const gridOptions: VxeGridProps<CdnMessage | CdnNotificationTask> = {
  height: 'auto',
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          const query = new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: values,
          });
          return await (props.kind === 'message'
            ? fetchCdnMessages(query)
            : fetchCdnNotificationTasks(query));
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('system.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('system.fields.id'), width: 100 },
    {
      field: 'userId',
      title: $t('system.fields.userId'),
      width: 100,
      // 0 是发给管理员的系统通知，没有归属客户。 / 0 means a system notice, not a customer's.
      formatter: ({ cellValue }) =>
        Number(cellValue) ? String(cellValue) : $t('system.systemOwner'),
    },
    { field: 'title', title: $t('system.fields.title'), minWidth: 160 },
    ...(props.kind === 'message'
      ? [
          {
            field: 'type',
            title: $t('system.fields.type'),
            formatter: valueColumn('messageType'),
          },
          { field: 'userPackageId', title: $t('system.fields.userPackageId') },
          { field: 'siteId', title: $t('system.fields.siteId') },
        ]
      : [
          {
            field: 'channel',
            title: $t('system.fields.channel'),
            formatter: valueColumn('channel'),
          },
          {
            field: 'status',
            title: $t('system.fields.status'),
            formatter: valueColumn('status'),
          },
          { field: 'attempts', title: $t('system.fields.attempts') },
        ]),
    {
      field: 'createdAt',
      title: $t('system.fields.createdAt'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'action',
      title: $t('system.actions'),
      slots: { default: 'action' },
      width: 100,
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: fields.map((field) => ({
      fieldName: field,
      component: field === 'userId' ? 'CdnCustomerSelect' : 'Input',
      label: $t(`system.fields.${field}`),
    })),
  },
});
const [Drawer, drawer] = useVbenDrawer({ connectedComponent: DetailDrawer });
function detail(id: string) {
  drawer.setData({ kind: props.kind, id });
  drawer.open();
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="system-record-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('system.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid
      :table-title="
        $t(kind === 'message' ? 'system.messages' : 'system.notifications')
      "
      :data-testid="`${kind}-grid`"
    >
      <template #action="{ row }">
        <a-button
          type="link"
          data-testid="system-record-open"
          @click="detail(row.id)"
        >
          {{ $t('system.detail') }}
        </a-button>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
