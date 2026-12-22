<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnNode, CdnNodeAction } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnNode,
  fetchCdnNodes,
  nodeActionName,
  nodeStatusColor,
  nodeStatusName,
  nodeStatusOptions,
  PaginationQuery,
  useCdnNodeAction,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import InstallDrawer from './install-drawer.vue';
import IPsDrawer from './ips-drawer.vue';
import LifecycleDrawer from './lifecycle-drawer.vue';
import LifecycleProgress from './lifecycle-progress.vue';
import NodeDrawer from './node-drawer.vue';
import PublishStatus from './publish-status.vue';
import TokenHistory from './token-history.vue';
import UpgradeDrawer from './upgrade-drawer.vue';
import UpgradeProgress from './upgrade-progress.vue';

const error = ref('');
const actionRequest = useCdnNodeAction();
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
    { type: 'checkbox', width: 45 },
    { field: 'id', title: $t('cdn.id'), width: 150 },
    { field: 'name', title: $t('cdn.name'), minWidth: 150 },
    { field: 'mainIp', title: $t('nodes.mainIp'), minWidth: 150 },
    {
      field: 'labels',
      title: $t('l2.nodeLabels'),
      minWidth: 160,
      slots: { default: 'labels' },
    },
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
      width: 500,
      // Pending nodes have more actions; wrap them instead of clipping links.
      showOverflow: false,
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
const [Upgrade, upgrade] = useVbenDrawer({ connectedComponent: UpgradeDrawer });
const [UpgradeStatus, upgradeStatus] = useVbenDrawer({
  connectedComponent: UpgradeProgress,
});
function beginUpgrade() {
  const rows = (grid.grid?.getCheckboxRecords() ?? []) as CdnNode[];
  upgrade.setData({ nodeIds: rows.map((r) => r.id ?? '') });
  upgrade.open();
}
function showUpgrade(id: string) {
  upgradeStatus.setData({ id });
  upgradeStatus.open();
}
const [Lifecycle, lifecycle] = useVbenDrawer({
  connectedComponent: LifecycleDrawer,
});
const [Progress, progress] = useVbenDrawer({
  connectedComponent: LifecycleProgress,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function showProgress(nodeId: string, expectedOperationId?: string) {
  progress.setData({ nodeId, expectedOperationId });
  progress.open();
}
function openAction(row: CdnNode, action: CdnNodeAction) {
  lifecycle.setData({ row, action });
  lifecycle.open();
}
async function runAction(row: CdnNode, action: CdnNodeAction) {
  error.value = '';
  try {
    const current = await fetchCdnNode(row.id ?? '');
    const operation = await actionRequest.mutateAsync({
      id: current.id,
      revision: current.revision,
      action,
      areaId: undefined,
      type: undefined,
      oldNodeId: undefined,
      oldRevision: undefined,
      ipMappings: [],
    });
    notification.success({ message: $t('lifecycle.queued') });
    showProgress(current.id ?? '', operation.id);
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('lifecycle.submitFailed');
  }
}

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
          <a-button
            v-access:code="['cdn:node:manage']"
            data-testid="node-upgrade"
            @click="beginUpgrade"
          >
            {{ $t('upgrade.title') }}
          </a-button>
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
      <template #labels="{ row }">
        <a-typography-text :title="(row.labels || []).join(', ')">
          {{ (row.labels || []).join(', ') }}
        </a-typography-text>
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
        <a-space class="node-actions w-full" :size="0" wrap>
          <a-button
            type="link"
            data-testid="node-upgrade-progress"
            @click="
              upgradeStatus.setData({ nodeId: row.id });
              upgradeStatus.open();
            "
          >
            {{ $t('upgrade.progress') }}
          </a-button>
          <a-button
            type="link"
            data-testid="node-operation"
            @click="showProgress(row.id)"
          >
            {{ $t('lifecycle.progress') }}
          </a-button>
          <a-button
            v-if="row.status === 'NODE_STATUS_PENDING_INIT'"
            v-access:code="['cdn:node:manage']"
            type="link"
            data-testid="node-initialize"
            @click="openAction(row, 'NODE_ACTION_INITIALIZE')"
          >
            {{ $t('lifecycle.actionINITIALIZE') }}
          </a-button>
          <a-button
            v-if="row.status === 'NODE_STATUS_PENDING_INIT'"
            v-access:code="['cdn:node:manage']"
            type="link"
            data-testid="node-replace"
            @click="openAction(row, 'NODE_ACTION_REPLACE')"
          >
            {{ $t('lifecycle.actionREPLACE') }}
          </a-button>
          <a-popconfirm
            v-if="row.status === 'NODE_STATUS_DISABLED'"
            :title="$t('lifecycle.confirmENABLE')"
            @confirm="runAction(row, 'NODE_ACTION_ENABLE')"
          >
            <a-button
              v-access:code="['cdn:node:manage']"
              type="link"
              :loading="actionRequest.isPending.value"
              data-testid="node-enable"
            >
              {{ nodeActionName('NODE_ACTION_ENABLE') }}
            </a-button>
          </a-popconfirm>
          <a-popconfirm
            v-if="row.status === 'NODE_STATUS_ENABLED'"
            :title="$t('lifecycle.confirmDISABLE')"
            @confirm="runAction(row, 'NODE_ACTION_DISABLE')"
          >
            <a-button
              v-access:code="['cdn:node:manage']"
              type="link"
              :loading="actionRequest.isPending.value"
              data-testid="node-disable"
            >
              {{ nodeActionName('NODE_ACTION_DISABLE') }}
            </a-button>
          </a-popconfirm>
          <a-popconfirm
            v-if="row.status !== 'NODE_STATUS_DELETING'"
            :title="$t('lifecycle.confirmDELETE')"
            @confirm="runAction(row, 'NODE_ACTION_DELETE')"
          >
            <a-button
              v-access:code="['cdn:node:manage']"
              type="link"
              danger
              :loading="actionRequest.isPending.value"
              data-testid="node-delete"
            >
              {{ nodeActionName('NODE_ACTION_DELETE') }}
            </a-button>
          </a-popconfirm>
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
          >
            {{ $t('cdn.edit') }}
          </a-button>
          <a-button
            v-access:code="['cdn:node:manage']"
            :disabled="row.status === 'NODE_STATUS_DELETING'"
            type="link"
            :aria-label="$t('nodes.additionalIPs')"
            data-testid="node-ips"
            @click="editIPs(row)"
          >
            {{ $t('nodes.additionalIPs') }}
          </a-button>
        </a-space>
      </template>
    </Grid>
    <EditDrawer />
    <Install />
    <IPs />
    <History />
    <Publication />
    <Lifecycle @submitted="showProgress" />
    <Progress />
    <Upgrade @submitted="showUpgrade" />
    <UpgradeStatus />
  </Page>
</template>

<style scoped>
/* 操作列的链接按钮收紧左右间距，避免 9 个按钮把列撑得很宽 / tighter link buttons in the action column */
.node-actions :deep(.ant-btn-link) {
  padding-inline: 6px;
}
</style>
