<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnArea } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchCdnAreas, PaginationQuery, useDeleteCdnArea } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import AreaDrawer from './area-drawer.vue';

const error = ref('');
const remove = useDeleteCdnArea();
const gridOptions: VxeGridProps<CdnArea> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchCdnAreas(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['sort', 'id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('nodes.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), width: 120 },
    { field: 'name', title: $t('cdn.name'), minWidth: 180 },
    {
      field: 'enabled',
      title: $t('nodes.enabled'),
      slots: { default: 'enabled' },
    },
    {
      field: 'isOverseas',
      title: $t('l2.isOverseas'),
      slots: { default: 'isOverseas' },
    },
    { field: 'l2ProbePort', title: $t('nodes.probePort') },
    { field: 'sort', title: $t('nodes.sort') },
    {
      field: 'updatedAt',
      title: $t('nodes.updated'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 140,
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [{ fieldName: 'name', component: 'Input', label: $t('cdn.name') }],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: AreaDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnArea) {
  drawer.setData({ row });
  drawer.open();
}
async function deleteRow(row: CdnArea) {
  if (!row.id) return;
  try {
    await remove.mutateAsync(row.id);
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('nodes.failed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="areas-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('nodes.areas')" data-testid="areas-grid">
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:area:manage']"
          type="primary"
          data-testid="area-create"
          @click="edit()"
        >
          {{ $t('nodes.createArea') }}
        </a-button>
      </template>
      <template #enabled="{ row }">
        <a-tag>
          {{ row.enabled ? $t('nodes.yes') : $t('nodes.no') }}
        </a-tag>
      </template>
      <template #isOverseas="{ row }">
        <a-tag>
          {{ row.isOverseas ? $t('nodes.yes') : $t('nodes.no') }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          v-access:code="['cdn:area:manage']"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('cdn.edit')"
          data-testid="area-edit"
          @click="edit(row)"
        />
        <a-popconfirm
          :title="$t('cdn.confirmDelete')"
          @confirm="deleteRow(row)"
        >
          <a-button
            v-access:code="['cdn:area:manage']"
            type="link"
            danger
            :icon="h(LucideTrash2)"
            :aria-label="$t('cdn.delete')"
            data-testid="area-delete"
          />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
