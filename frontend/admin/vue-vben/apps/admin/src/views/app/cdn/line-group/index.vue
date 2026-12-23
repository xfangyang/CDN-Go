<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnLineGroup } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import {
  LucideFilePenLine,
  LucideNotebookPen,
  LucideTrash2,
} from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnAreas,
  fetchLineGroups,
  lineMemberStats,
  lineValidationName,
  PaginationQuery,
  useDeleteLineGroup,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import GroupDrawer from './group-drawer.vue';
import MembersDrawer from './members-drawer.vue';

const error = ref('');
const removeGroup = useDeleteLineGroup();
// 列表显示区域名称；取不到名称时仍显示编号。
const areaNames = new Map<string, string>();
async function loadAreaNames() {
  try {
    const areas = await fetchCdnAreas(new PaginationQuery({}));
    for (const area of areas.items ?? []) {
      areaNames.set(String(area.id), area.name ?? '');
    }
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
  }
}
const options: VxeGridProps<CdnLineGroup> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  columns: [
    { field: 'id', title: $t('cdn.id'), minWidth: 70 },
    { field: 'name', title: $t('cdn.name'), minWidth: 150 },
    {
      field: 'areaId',
      title: $t('lines.area'),
      minWidth: 110,
      formatter: ({ cellValue }: { cellValue: unknown }) =>
        areaNames.get(String(cellValue)) || String(cellValue ?? ''),
    },
    { field: 'resolveLabel', title: $t('lines.label'), minWidth: 170 },
    {
      field: 'memberStats',
      title: $t('lines.members'),
      minWidth: 210,
      slots: { default: 'stats' },
    },
    {
      field: 'validationStatus',
      title: $t('lines.validation'),
      minWidth: 180,
      slots: { default: 'validation' },
    },
    { field: 'l2ConfigId', title: $t('lines.l2'), minWidth: 90 },
    { field: 'sort', title: $t('lines.sort'), width: 80 },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 140,
      slots: { default: 'action' },
    },
  ],
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          await loadAreaNames();
          return await fetchLineGroups(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['sort', 'id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('lines.failed');
          throw error_;
        }
      },
    },
  },
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: options,
  formOptions: {
    schema: [{ fieldName: 'name', component: 'Input', label: $t('cdn.name') }],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: GroupDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Members, members] = useVbenDrawer({
  connectedComponent: MembersDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnLineGroup) {
  drawer.setData({ row });
  drawer.open();
}
function configure(row: CdnLineGroup) {
  members.setData({ id: row.id });
  members.open();
}
async function remove(row: CdnLineGroup) {
  if (!row.id || !row.revision) return;
  try {
    await removeGroup.mutateAsync({ id: row.id, revision: row.revision });
    notification.success({ message: $t('lines.deleted') });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('lines.failed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="lines-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('lines.title')" data-testid="lines-grid">
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:line:manage']"
          type="primary"
          data-testid="lines-create"
          @click="edit()"
        >
          {{ $t('lines.create') }}
        </a-button>
      </template>
      <template #stats="{ row }">{{ lineMemberStats(row) || '—' }}</template>
      <template #validation="{ row }">
        <a-tag>{{ lineValidationName(row.validationStatus) }}</a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          type="link"
          :icon="h(LucideNotebookPen)"
          :aria-label="$t('lines.configure')"
          data-testid="lines-configure"
          @click="configure(row)"
        />
        <a-button
          v-access:code="['cdn:line:manage']"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('cdn.edit')"
          data-testid="lines-edit"
          @click="edit(row)"
        />
        <a-popconfirm :title="$t('cdn.confirmDelete')" @confirm="remove(row)">
          <a-button
            v-access:code="['cdn:line:manage']"
            type="link"
            danger
            :icon="h(LucideTrash2)"
            :aria-label="$t('cdn.delete')"
            data-testid="lines-delete"
          />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer /><Members />
  </Page>
</template>
