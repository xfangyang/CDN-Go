<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnSystemTask } from '#/api';

import { ref } from 'vue';

import { useAccess } from '@vben/access';
import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchSystemTasks,
  PaginationQuery,
  taskCanCancel,
  useCancelSystemTask,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueColumn, valueLabel } from '#/utils/value-label';

import Detail from './task-detail-drawer.vue';

const error = ref('');
const access = useAccess();
const cancelTask = useCancelSystemTask();
const states = [
  'PENDING',
  'RUNNING',
  'RETRY',
  'SUCCEEDED',
  'FAILED',
  'CANCELLED',
];
const gridOptions: VxeGridProps<CdnSystemTask> = {
  height: 'auto',
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchSystemTasks(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['-id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('tasks.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    ...[
      'id',
      'priority',
      'name',
      'type',
      'resourceType',
      'resourceId',
      'dependsOn',
      'status',
      'failures',
      'attempts',
    ].map((field) => ({
      field,
      title: $t(`tasks.fields.${field}`),
      // 数字列收窄，让最后几列不被固定的操作列挡住。 / Keep numeric columns narrow.
      minWidth: ['name', 'resourceType', 'status', 'type'].includes(field)
        ? 110
        : 80,
      ...(field === 'status' ? { formatter: valueColumn('status') } : {}),
      ...(['name', 'type'].includes(field)
        ? { formatter: valueColumn('task') }
        : {}),
      ...(field === 'resourceType'
        ? { formatter: valueColumn('resourceType') }
        : {}),
    })),
    {
      field: 'startedAt',
      title: $t('tasks.fields.startedAt'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'durationMs',
      title: $t('tasks.fields.durationMs'),
      minWidth: 100,
    },
    {
      field: 'action',
      title: $t('system.actions'),
      slots: { default: 'action' },
      width: 160,
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      { fieldName: 'id', component: 'Input', label: $t('tasks.fields.id') },
      { fieldName: 'name', component: 'Input', label: $t('tasks.fields.name') },
      { fieldName: 'type', component: 'Input', label: $t('tasks.fields.type') },
      {
        fieldName: 'status',
        component: 'Select',
        label: $t('tasks.fields.status'),
        componentProps: {
          allowClear: true,
          options: states.map((value) => ({
            value,
            label: valueLabel('status', value),
          })),
        },
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({ connectedComponent: Detail });
function open(id: string) {
  drawer.setData({ id });
  drawer.open();
}
async function cancel(row: CdnSystemTask) {
  try {
    await cancelTask.mutateAsync(row);
    notification.success({ message: $t('tasks.cancelAccepted') });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({ message: $t('tasks.failed') });
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="task-list-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('system.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('tasks.title')" data-testid="system-task-grid">
      <template #action="{ row }">
        <a-button type="link" data-testid="task-open" @click="open(row.id)">
          {{ $t('system.detail') }}
        </a-button>
        <a-popconfirm
          v-if="
            access.hasAccessByCodes(['cdn:task:cancel']) && taskCanCancel(row)
          "
          :title="$t('tasks.confirmCancel')"
          @confirm="cancel(row)"
        >
          <a-button
            danger
            type="link"
            :loading="cancelTask.isPending.value"
            data-testid="task-cancel"
          >
            {{ $t('tasks.cancel') }}
          </a-button>
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
