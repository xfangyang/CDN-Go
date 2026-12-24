<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnCacheTask } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchCdnCacheTasks, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import CacheTaskDrawer from './cache-task-drawer.vue';

// M6-08 / §9.11: every user's purge and preload records with node progress.
const error = ref('');
const statusColor: Record<string, string> = {
  CACHE_TASK_STATUS_FAILED: 'red',
  CACHE_TASK_STATUS_RUNNING: 'blue',
  CACHE_TASK_STATUS_SUCCEEDED: 'green',
};
const gridOptions: VxeGridProps<CdnCacheTask> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchCdnCacheTasks(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: { userId: values.userId?.trim() },
              orderBy: ['-id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('cache.submitFailed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), width: 100 },
    { field: 'userId', title: $t('cache.userId'), width: 110 },
    {
      field: 'type',
      title: $t('cache.type'),
      width: 120,
      formatter: ({ cellValue }) => $t(`cache.enum.${cellValue}`),
    },
    {
      field: 'targets',
      title: $t('cache.targets'),
      minWidth: 280,
      formatter: ({ cellValue }) => (cellValue ?? []).join(', '),
    },
    {
      field: 'nodeTotal',
      title: $t('cache.progress'),
      width: 220,
      formatter: ({ row }) =>
        $t('cache.progressText', {
          done: row.nodeDone ?? 0,
          failed: row.nodeFailed ?? 0,
          total: row.nodeTotal ?? 0,
        }),
    },
    {
      field: 'status',
      title: $t('cache.status'),
      width: 110,
      slots: { default: 'status' },
    },
    {
      field: 'createdAt',
      title: $t('cache.createdAt'),
      formatter: 'formatDateTime',
      width: 170,
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        fieldName: 'userId',
        componentProps: { load: fetchOwnerOptions },
        component: 'CdnEntitySelect',
        label: $t('cache.userId'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: CacheTaskDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="cache-tasks-error"
    />
    <Grid :table-title="$t('cache.title')" data-testid="cache-tasks-grid">
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:cache-task:manage']"
          type="primary"
          data-testid="cache-task-create"
          @click="drawer.open()"
        >
          {{ $t('cache.submit') }}
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag :color="statusColor[row.status ?? '']">
          {{ $t(`cache.enum.${row.status}`) }}
        </a-tag>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
