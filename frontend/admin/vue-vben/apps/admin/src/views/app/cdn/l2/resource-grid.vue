<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnL2Condition, CdnL2Config } from '#/api';

import { h, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchL2Conditions,
  fetchL2Configs,
  l2LoadMethodName,
  l2ModeName,
  PaginationQuery,
  useDeleteL2Condition,
  useDeleteL2Config,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import ConditionDrawer from './condition-drawer.vue';
import ConfigDrawer from './config-drawer.vue';
import MembersDrawer from './members-drawer.vue';

const props = defineProps<{ kind: 'conditions' | 'configs' }>();
type Row = CdnL2Condition | CdnL2Config;
const isConfig = props.kind === 'configs';
const error = ref('');
const deleting = ref(false);
const removeConfig = useDeleteL2Config();
const removeCondition = useDeleteL2Condition();
const gridOptions: VxeGridProps<Row> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          const query = new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: { name: values.name },
            orderBy: ['id'],
          });
          return await (isConfig
            ? fetchL2Configs(query)
            : fetchL2Conditions(query));
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('l2.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), width: 150 },
    { field: 'name', title: $t('cdn.name'), minWidth: 180 },
    ...(isConfig
      ? [
          { field: 'areaId', title: $t('l2.area'), width: 150 },
          {
            field: 'mode',
            title: $t('l2.mode'),
            slots: { default: 'mode' },
            minWidth: 160,
          },
          {
            field: 'loadMethod',
            title: $t('l2.loadMethod'),
            slots: { default: 'method' },
            minWidth: 180,
          },
          {
            field: 'lineGroupCount',
            title: $t('l2.lineReferences'),
            width: 120,
          },
        ]
      : [
          {
            field: 'builtin',
            title: $t('l2.builtin'),
            slots: { default: 'builtin' },
            width: 130,
          },
        ]),
    { field: 'memberCount', title: $t('l2.memberCount'), width: 120 },
    { field: 'revision', title: $t('l2.revision'), width: 100 },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: isConfig ? 230 : 190,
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
const [Config, config] = useVbenDrawer({
  connectedComponent: ConfigDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Condition, condition] = useVbenDrawer({
  connectedComponent: ConditionDrawer,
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
function edit(row?: Row) {
  const drawer = isConfig ? config : condition;
  drawer.setData({ row });
  drawer.open();
}
function showMembers(id: string) {
  members.setData({ id });
  members.open();
}
async function deleteRow(row: Row) {
  if (!row.id || !row.revision || deleting.value) return;
  deleting.value = true;
  error.value = '';
  try {
    const request = { id: row.id, revision: row.revision };
    await (isConfig
      ? removeConfig.mutateAsync(request)
      : removeCondition.mutateAsync(request));
    notification.success({ message: $t('l2.deleted') });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.deleteFailed');
    // A fresh query is necessary before any further revision-guarded deletion.
    await grid.reload();
    error.value = $t('l2.deleteFailed');
  } finally {
    deleting.value = false;
  }
}
</script>
<template>
  <a-alert
    v-if="error"
    type="error"
    :message="error"
    :data-testid="`l2-${kind}-error`"
  >
    <template #action>
      <a-button @click="grid.reload()">
        {{ $t('cdn.retry') }}
      </a-button>
    </template>
  </a-alert>
  <Grid
    :table-title="$t(isConfig ? 'l2.configs' : 'l2.conditions')"
    :data-testid="`l2-${kind}-grid`"
  >
    <template #toolbar-tools>
      <a-button
        v-access:code="['cdn:l2:manage']"
        type="primary"
        :data-testid="isConfig ? 'l2-config-create' : 'l2-condition-create'"
        @click="edit()"
      >
        {{ $t(isConfig ? 'l2.createConfig' : 'l2.createCondition') }}
      </a-button>
    </template>
    <template #mode="{ row }">{{ l2ModeName(row.mode) }}</template>
    <template #method="{ row }">
      {{ l2LoadMethodName(row.loadMethod) }}
    </template>
    <template #builtin="{ row }">
      <a-tag>
        {{ $t(row.builtin ? 'l2.builtin' : 'l2.custom') }}
      </a-tag>
    </template>
    <template #action="{ row }">
      <a-button
        v-if="isConfig"
        type="link"
        data-testid="l2-config-members"
        @click="showMembers(row.id)"
      >
        {{ $t('l2.members') }}
      </a-button>
      <a-button
        v-else
        type="link"
        data-testid="l2-condition-view"
        @click="edit(row)"
      >
        {{ $t('l2.view') }}
      </a-button>
      <a-button
        v-if="isConfig || !row.builtin"
        v-access:code="['cdn:l2:manage']"
        type="link"
        :icon="h(LucideFilePenLine)"
        :aria-label="$t('cdn.edit')"
        :data-testid="isConfig ? 'l2-config-edit' : 'l2-condition-edit'"
        @click="edit(row)"
      />
      <a-popconfirm
        v-if="isConfig || !row.builtin"
        :title="
          $t(isConfig ? 'l2.deleteConfigConfirm' : 'l2.deleteConditionConfirm')
        "
        @confirm="deleteRow(row)"
      >
        <a-button
          v-access:code="['cdn:l2:manage']"
          type="link"
          danger
          :disabled="deleting"
          :icon="h(LucideTrash2)"
          :aria-label="$t('cdn.delete')"
          :data-testid="isConfig ? 'l2-config-delete' : 'l2-condition-delete'"
        />
      </a-popconfirm>
    </template>
  </Grid>
  <Config /><Condition /><Members />
</template>
