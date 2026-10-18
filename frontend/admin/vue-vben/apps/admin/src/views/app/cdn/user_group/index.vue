<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnUserGroup } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnGroups,
  PaginationQuery,
  useDefaultCdnGroup,
  useDeleteCdnGroup,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import GroupDrawer from './user-group-drawer.vue';

const error = ref('');
const remove = useDeleteCdnGroup();
const makeDefault = useDefaultCdnGroup();
const gridOptions: VxeGridProps<CdnUserGroup> = {
  height: 'auto',
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchCdnGroups(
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
    { field: 'id', title: $t('cdn.id'), width: 100 },
    { field: 'name', title: $t('cdn.name'), minWidth: 180 },
    {
      field: 'isDefault',
      title: $t('cdn.default'),
      slots: { default: 'default' },
    },
    { field: 'remark', title: $t('cdn.remark'), minWidth: 180 },
    {
      field: 'createdAt',
      title: $t('cdn.created'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      width: 240,
      fixed: 'right',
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
  connectedComponent: GroupDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnUserGroup) {
  drawer.setData({ create: !row, row });
  drawer.open();
}
async function action(row: CdnUserGroup, kind: 'default' | 'delete') {
  if (!row.id || !row.revision) return;
  try {
    await (kind === 'delete'
      ? remove.mutateAsync(row.id)
      : makeDefault.mutateAsync({ id: row.id, revision: row.revision }));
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
      data-testid="groups-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>

    <Grid :table-title="$t('cdn.groups')" data-testid="groups-grid">
      <template #toolbar-tools>
        <a-button
          type="primary"
          v-access:code="['sys:platform_admin', 'cdn:user-group:manage']"
          data-testid="group-create"
          @click="edit()"
        >
          {{ $t('cdn.createGroup') }}
        </a-button>
      </template>

      <template #default="{ row }">
        <a-tag v-if="row.isDefault" data-testid="group-default">
          {{ $t('cdn.default') }}
        </a-tag>
      </template>

      <template #action="{ row }">
        <a-button
          type="link"
          v-access:code="['sys:platform_admin', 'cdn:user-group:manage']"
          data-testid="group-edit"
          @click="edit(row)"
        >
          {{ $t('cdn.edit') }}
        </a-button>

        <a-popconfirm
          :title="$t('cdn.confirmDefault')"
          @confirm="action(row, 'default')"
        >
          <a-button
            :disabled="row.isDefault"
            type="link"
            v-access:code="['sys:platform_admin', 'cdn:user-group:manage']"
            data-testid="group-set-default"
          >
            {{ $t('cdn.makeDefault') }}
          </a-button>
        </a-popconfirm>

        <a-popconfirm
          :title="$t('cdn.confirmDelete')"
          @confirm="action(row, 'delete')"
        >
          <a-button
            :disabled="row.isDefault"
            danger
            type="link"
            v-access:code="['sys:platform_admin', 'cdn:user-group:manage']"
            data-testid="group-delete"
          >
            {{ $t('cdn.delete') }}
          </a-button>
        </a-popconfirm>
      </template>
    </Grid>

    <Drawer />
  </Page>
</template>
