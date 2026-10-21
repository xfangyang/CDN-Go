<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnNode } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine } from '@vben/icons';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnNodes,
  nodeStatusColor,
  nodeStatusName,
  nodeStatusOptions,
  PaginationQuery,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import InstallDrawer from './install-drawer.vue';
import IPsDrawer from './ips-drawer.vue';
import NodeDrawer from './node-drawer.vue';
import PublishStatus from './publish-status.vue';
import TokenHistory from './token-history.vue';

const error = ref('');
const gridOptions: VxeGridProps<CdnNode> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchCdnNodes(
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
    { field: 'id', title: $t('cdn.id'), width: 150 },
    { field: 'name', title: $t('cdn.name'), minWidth: 150 },
    { field: 'mainIp', title: $t('nodes.mainIp'), minWidth: 150 },
    { field: 'areaId', title: $t('nodes.areaId'), width: 120 },
    {
      field: 'type',
      title: $t('nodes.type'),
      width: 100,
      slots: { default: 'type' },
    },
    {
      field: 'status',
      title: $t('nodes.status'),
      width: 150,
      slots: { default: 'status' },
    },
    {
      field: 'online',
      title: $t('nodes.online'),
      slots: { default: 'online' },
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 290,
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      { fieldName: 'id', component: 'Input', label: $t('cdn.id') },
      { fieldName: 'name', component: 'Input', label: $t('cdn.name') },
      { fieldName: 'ip', component: 'Input', label: $t('nodes.ipSearch') },
      {
        fieldName: 'status',
        component: 'Select',
        label: $t('nodes.status'),
        componentProps: { options: nodeStatusOptions, allowClear: true },
      },
    ],
  },
});
const [EditDrawer, editDrawer] = useVbenDrawer({
  connectedComponent: NodeDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Install, install] = useVbenDrawer({ connectedComponent: InstallDrawer });
const [IPs, ips] = useVbenDrawer({
  connectedComponent: IPsDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Publication, publication] = useVbenDrawer({
  connectedComponent: PublishStatus,
});
const [History, history] = useVbenDrawer({ connectedComponent: TokenHistory });
function edit(row: CdnNode) {
  editDrawer.setData({ row });
  editDrawer.open();
}
function editIPs(row: CdnNode) {
  ips.setData({ row });
  ips.open();
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      type="info"
      :message="$t('nodes.lifecycleUnavailable')"
      data-testid="node-actions-unavailable"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="nodes-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('nodes.nodes')" data-testid="nodes-grid">
      <template #toolbar-tools>
        <a-space>
          <a-button data-testid="token-history" @click="history.open()">
            {{ $t('nodes.history') }}
          </a-button>
          <a-button
            v-access:code="['cdn:node:install']"
            type="primary"
            data-testid="node-install"
            @click="install.open()"
          >
            {{ $t('nodes.newInstallation') }}
          </a-button>
        </a-space>
      </template>
      <template #type="{ row }">
        <a-tag>
          {{ row.type?.replace('NODE_TYPE_', '') || $t('nodes.unset') }}
        </a-tag>
      </template>
      <template #status="{ row }">
        <a-tag :color="nodeStatusColor(row.status)">
          {{ nodeStatusName(row.status) }}
        </a-tag>
      </template>
      <template #online="{ row }">
        <a-tag :data-testid="`node-online-${row.id}`">
          {{ row.online ? $t('nodes.yes') : $t('nodes.no') }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          type="link"
          :data-testid="`node-publication-${row.id}`"
          @click="
            publication.setData({ nodeId: row.id });
            publication.open();
          "
        >
          {{ $t('publish.title') }}
        </a-button>
        <a-button
          v-access:code="['cdn:node:manage']"
          :disabled="row.status === 'NODE_STATUS_DELETING'"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('cdn.edit')"
          data-testid="node-edit"
          @click="edit(row)"
        />
        <a-button
          v-access:code="['cdn:node:manage']"
          :disabled="row.status === 'NODE_STATUS_DELETING'"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('nodes.additionalIPs')"
          data-testid="node-ips"
          @click="editIPs(row)"
        />
      </template>
    </Grid>
    <EditDrawer />
    <Install />
    <IPs />
    <History />
    <Publication />
  </Page>
</template>
