<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';

import { h } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import { LucideEye } from '@vben/icons';
import { dateInputToUTC, deploymentNow } from '@vben/utils';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListPermissionAuditLogs,
  PaginationQuery,
  permissionAuditLogActionList,
  permissionAuditLogActionToColor,
  permissionAuditLogActionToName,
} from '#/api';
import { type auditservicev1_PermissionAuditLog as PermissionAuditLog } from '#/api';
import { $t } from '#/locales';
import { downloadTableFile } from '#/utils/csv';
import { valueColumn } from '#/utils/value-label';

import PermissionAuditLogDetailDrawer from './permission-audit-log-detail-drawer.vue';

const formOptions: VbenFormProps = {
  // 默认展开
  collapsed: false,
  // 控制表单是否显示折叠按钮
  showCollapseButton: false,
  // 按下回车时是否提交表单
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'targetType',
      label: $t('page.permissionAuditLog.targetType'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'operatorName',
      label: $t('page.permissionAuditLog.operatorName'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'action',
      label: $t('page.permissionAuditLog.action'),
      componentProps: {
        options: permissionAuditLogActionList,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        allowClear: true,
        showSearch: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'ipAddress',
      label: $t('page.permissionAuditLog.ipAddress'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'RangePicker',
      fieldName: 'createdAt',
      label: $t('page.permissionAuditLog.createdAt'),
      componentProps: {
        showTime: true,
        allowClear: true,
        presets: [
          {
            label: $t('ui.dateRange.today'),
            value: [
              deploymentNow().startOf('day'),
              deploymentNow().endOf('day'),
            ],
          },
          {
            label: $t('ui.dateRange.yesterday'),
            value: [
              deploymentNow().subtract(1, 'day').startOf('day'),
              deploymentNow().subtract(1, 'day').endOf('day'),
            ],
          },
          {
            label: $t('ui.dateRange.thisWeek'),
            value: [
              deploymentNow().startOf('week'),
              deploymentNow().endOf('week'),
            ],
          },
          {
            label: $t('ui.dateRange.lastWeek'),
            value: [
              deploymentNow().subtract(1, 'week').startOf('week'),
              deploymentNow().subtract(1, 'week').endOf('week'),
            ],
          },
          {
            label: $t('ui.dateRange.thisMonth'),
            value: [
              deploymentNow().startOf('month'),
              deploymentNow().endOf('month'),
            ],
          },
          {
            label: $t('ui.dateRange.lastMonth'),
            value: [
              deploymentNow().subtract(1, 'month').startOf('month'),
              deploymentNow().subtract(1, 'month').endOf('month'),
            ],
          },
        ],
      },
    },
  ],
};

const gridOptions: VxeGridProps<PermissionAuditLog> = {
  toolbarConfig: {
    custom: true,
    export: true,
    // import: true,
    refresh: true,
    zoom: true,
  },
  height: 'auto',
  exportConfig: {},
  pagerConfig: {},
  rowConfig: {
    isHover: true,
  },
  stripe: true,

  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        let startTime: any;
        let endTime: any;
        if (
          formValues.createdAt !== undefined &&
          formValues.createdAt.length === 2
        ) {
          startTime = dateInputToUTC(formValues.createdAt[0]);
          endTime = dateInputToUTC(formValues.createdAt[1]);
        }

        return await fetchListPermissionAuditLogs(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: {
              username: formValues.username,
              action: formValues.action,
              path: formValues.path,
              ipAddress: formValues.ipAddress,
              created_at__gte: startTime,
              created_at__lte: endTime,
            },
            orderBy: ['-created_at'],
          }),
        );
      },
    },
  },

  columns: [
    {
      title: $t('page.permissionAuditLog.createdAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('page.permissionAuditLog.action'),
      field: 'action',
      slots: { default: 'actionTag' },
    },
    {
      title: $t('page.permissionAuditLog.targetType'),
      field: 'targetType',
      formatter: valueColumn('resourceType'),
    },
    { title: $t('page.permissionAuditLog.targetName'), field: 'targetName' },
    { title: $t('page.permissionAuditLog.reason'), field: 'reason' },
    {
      title: $t('page.permissionAuditLog.operatorName'),
      field: 'operatorName',
    },
    {
      title: $t('page.permissionAuditLog.ipAddress'),
      field: 'ipAddress',
      width: 140,
    },
    {
      title: $t('ui.table.action'),
      field: 'operation',
      fixed: 'right',
      slots: { default: 'action' },
      width: 80,
    },
  ],
};

const [Grid] = useVbenVxeGrid({ gridOptions, formOptions });

const [Drawer, drawerApi] = useVbenDrawer({
  connectedComponent: PermissionAuditLogDetailDrawer,
});

function handleView(row: PermissionAuditLog) {
  drawerApi.setData({ row });
  drawerApi.open();
}

// 导出全部：按当前条件聚合拉取（上限 1 万行）生成 CSV
async function handleExportAll(info: { key: number | string }) {
  const format = String(info.key);
  if (format !== 'csv' && format !== 'xlsx') return;
  const pageSize = 1000;
  const maxRows = 10_000;
  const rows: any[] = [];
  for (let p = 1; rows.length < maxRows; p++) {
    const resp = await fetchListPermissionAuditLogs(
      new PaginationQuery({ paging: { page: p, pageSize } }),
    );
    const items = (resp.items ?? []) as any[];
    rows.push(...items);
    if (items.length < pageSize) break;
  }
  const gridColumns = (gridOptions.columns ?? []) as any[];
  const cols = gridColumns
    .filter((c) => c.field)
    .map((c) => ({ title: c.title as string, key: c.field as string }));
  await downloadTableFile(
    format,
    `permission-audit-logs-${Date.now()}`,
    cols,
    rows.slice(0, maxRows),
  );
}
</script>

<template>
  <Page auto-content-height>
    <Grid :table-title="$t('menu.log.permissionAuditLog')">
      <template #toolbar-tools>
        <a-dropdown class="mr-2">
          <a-button>{{ $t('ui.button.exportAll') }}</a-button>
          <template #overlay>
            <a-menu @click="handleExportAll">
              <a-menu-item key="csv">
                {{ $t('ui.button.exportFormatCsv') }}
              </a-menu-item>
              <a-menu-item key="xlsx">
                {{ $t('ui.button.exportFormatXlsx') }}
              </a-menu-item>
            </a-menu>
          </template>
        </a-dropdown>
      </template>
      <template #actionTag="{ row }">
        <a-tag :color="permissionAuditLogActionToColor(row.action)">
          {{ permissionAuditLogActionToName(row.action) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button type="link" :icon="h(LucideEye)" @click="handleView(row)" />
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
