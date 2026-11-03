<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnMonitorGroup, CdnMonitorPoint, CdnMonitorPolicy } from '#/api';

import { computed, h, ref } from 'vue';

import { useAccess } from '@vben/access';
import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideDownload, LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchMonitorGroups,
  fetchMonitorPoints,
  fetchMonitorPolicies,
  monitorBooleanColor,
  monitorBooleanName,
  monitorScopeName,
  monitorValueName,
  PaginationQuery,
  useDeleteMonitorGroup,
  useDeleteMonitorPoint,
  useDeleteMonitorPolicy,
  useMasterLicense,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import InstallationDrawer from './installation-drawer.vue';
import ResourceDrawer from './resource-drawer.vue';

const props = defineProps<{ kind: 'groups' | 'points' | 'policies' }>();
type Row = Partial<CdnMonitorGroup & CdnMonitorPoint & CdnMonitorPolicy>;
const error = ref('');
const access = useAccess();
const license = useMasterLicense();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:monitor:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const removePoint = useDeleteMonitorPoint();
const removeGroup = useDeleteMonitorGroup();
const removePolicy = useDeleteMonitorPolicy();
const fieldsByKind = {
  points: [
    'regionLabel',
    'enabled',
    'registered',
    'valid',
    'groupIds',
    'heartbeatIntervalSeconds',
    'pollIntervalSeconds',
    'requestTimeoutMs',
    'concurrency',
    'monitorVersion',
    'hostname',
    'os',
    'arch',
    'capabilities',
  ],
  groups: ['minimumValidPoints', 'failureRatio', 'validPoints', 'pointCount'],
  policies: [
    'scope',
    'areaId',
    'nodeId',
    'nodeIpId',
    'enabled',
    'protocol',
    'port',
    'path',
    'host',
    'expectedStatus',
    'timeoutMs',
    'intervalSeconds',
    'consecutiveThreshold',
    'action',
    'groupIds',
  ],
};
const fields = fieldsByKind[props.kind];
const columns: VxeGridProps<Row>['columns'] = [
  { field: 'id', title: $t('monitor.fields.id'), minWidth: 100 },
  { field: 'name', title: $t('monitor.fields.name'), minWidth: 200 },
  ...fields.map((field) => ({
    field,
    title: $t(`monitor.fields.${field}`),
    minWidth: 130,
    slots: { default: 'value' },
  })),
  ...(props.kind === 'points'
    ? [
        {
          field: 'lastHeartbeatAt',
          title: $t('monitor.fields.lastHeartbeatAt'),
          formatter: 'formatDateTime',
          width: 180,
        },
      ]
    : []),
  {
    field: 'updatedAt',
    title: $t('monitor.fields.updatedAt'),
    formatter: 'formatDateTime',
    width: 180,
  },
  {
    field: 'actions',
    title: $t('cdn.actions'),
    fixed: 'right',
    width: props.kind === 'points' ? 150 : 100,
    slots: { default: 'actions' },
  },
];
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    height: 'auto',
    pagerConfig: {},
    rowConfig: { keyField: 'id' },
    toolbarConfig: { refresh: true },
    columns,
    proxyConfig: {
      ajax: {
        query: async (
          { page }: { page: { currentPage: number; pageSize: number } },
          values: Record<string, unknown>,
        ) => {
          error.value = '';
          try {
            const query = new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['-id'],
            });
            if (props.kind === 'points') return await fetchMonitorPoints(query);
            if (props.kind === 'groups') return await fetchMonitorGroups(query);
            return await fetchMonitorPolicies(query);
          } catch (error_) {
            console.error(safeCdnRequestError(error_));
            error.value = $t('monitor.failed');
            throw safeCdnRequestError(error_);
          }
        },
      },
    },
  },
  formOptions: {
    schema: [
      { fieldName: 'id', component: 'Input', label: $t('monitor.fields.id') },
      {
        fieldName: 'name',
        component: 'Input',
        label: $t('monitor.fields.name'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: ResourceDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Installation, installation] = useVbenDrawer({
  connectedComponent: InstallationDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: Row) {
  drawer.setData({ kind: props.kind, row });
  drawer.open();
}
function install(row: Row) {
  installation.setData({ id: row.id });
  installation.open();
}
function display(row: Row, field: string) {
  const value = row[field as keyof Row];
  if (field === 'scope') return monitorScopeName(String(value || ''));
  if (field === 'action')
    return ['NONE', 'PAUSE'].includes(String(value))
      ? $t(`monitor.actions.${value}`)
      : monitorValueName(value);
  if (Array.isArray(value))
    return value.join(', ') || $t('monitor.unconfigured');
  return monitorValueName(value);
}
async function remove(row: Row) {
  if (!editable.value || !row.id || !row.revision) return;
  try {
    const request = { id: row.id, revision: row.revision };
    if (props.kind === 'points') await removePoint.mutateAsync(request);
    else if (props.kind === 'groups') await removeGroup.mutateAsync(request);
    else await removePolicy.mutateAsync(request);
    notification.success({ message: $t('monitor.deleted') });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({ message: $t('monitor.failed') });
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      type="info"
      :message="
        $t(
          kind === 'points'
            ? 'monitor.pointHint'
            : kind === 'groups'
              ? 'monitor.groupHint'
              : 'monitor.policyHint',
        )
      "
      class="mb-4"
    />
    <a-alert
      v-if="!editable"
      type="warning"
      :message="$t('monitor.readonly')"
      class="mb-4"
      data-testid="monitor-readonly"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="monitor-list-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('monitor.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid
      :table-title="$t(`monitor.${kind}`)"
      :data-testid="`monitor-${kind}-grid`"
    >
      <template #toolbar-tools>
        <a-button
          v-if="editable"
          type="primary"
          data-testid="monitor-create"
          @click="edit()"
        >
          {{ $t('monitor.create') }}
        </a-button>
      </template>
      <template #value="{ row, column }">
        <a-tag
          v-if="['enabled', 'registered', 'valid'].includes(column.field)"
          :color="monitorBooleanColor(row[column.field])"
        >
          {{
            monitorBooleanName(row[column.field], column.field !== 'enabled')
          }}
        </a-tag>
        <template v-else>{{ display(row, column.field) }}</template>
      </template>
      <template #actions="{ row }">
        <a-button
          v-if="editable"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('monitor.edit')"
          data-testid="monitor-edit"
          @click="edit(row)"
        />
        <a-button
          v-if="kind === 'points'"
          type="link"
          :icon="h(LucideDownload)"
          :aria-label="$t('monitor.installation')"
          data-testid="monitor-installation"
          @click="install(row)"
        />
        <a-popconfirm
          v-if="editable"
          :title="$t('monitor.deleteWarning')"
          :ok-text="$t('ui.button.ok')"
          :cancel-text="$t('ui.button.cancel')"
          @confirm="remove(row)"
        >
          <a-button
            type="link"
            danger
            :icon="h(LucideTrash2)"
            :aria-label="$t('monitor.delete')"
            data-testid="monitor-delete"
          />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer /><Installation />
  </Page>
</template>
