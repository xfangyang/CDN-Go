<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { NodeMonitorRow } from '#/api';

import { onActivated, onDeactivated, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { dateInputToUTC } from '@vben/utils';

import { useIntervalFn } from '@vueuse/core';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchNodeMonitor, monitorValue, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { fetchAreaOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import Detail from './detail.vue';

const error = ref('');
const start = ref('');
const end = ref('');
const rangeMinutes = ref(5);
const gridOptions: VxeGridProps<NodeMonitorRow> = {
  height: 'auto',
  rowConfig: { keyField: 'nodeId' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        const formValues: Record<string, unknown> = {
          id: values.id,
          name: values.name,
          ip: values.ip,
          area_id: values.area_id,
          rank_by__eq: values.rank_by ?? 'bandwidth',
        };
        if (values.period === 'custom') {
          const range = values.customRange as
            Parameters<typeof dateInputToUTC>[0][] | undefined;
          if (!range?.[0] || !range[1]) {
            error.value = $t('nodeMonitor.invalidRange');
            throw new Error('NODE_MONITOR_TIME_RANGE_INVALID');
          }
          // Picker wall time is in the deployment zone, like the table. / M0-04
          formValues.start__eq = dateInputToUTC(range[0]);
          formValues.end__eq = dateInputToUTC(range[1]);
        } else formValues.range_minutes__eq = Number(values.period ?? 5);
        try {
          const result = await fetchNodeMonitor(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              orderBy: [],
              formValues,
            }),
          );
          start.value = result.start ?? '';
          end.value = result.end ?? '';
          rangeMinutes.value = Number(formValues.range_minutes__eq ?? 0);
          return result;
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('nodeMonitor.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'nodeId', title: $t('cdn.id'), width: 140 },
    { field: 'name', title: $t('cdn.name'), minWidth: 150 },
    { field: 'mainIp', title: $t('nodes.mainIp'), width: 150 },
    { field: 'areaId', title: $t('nodes.areaId'), width: 100 },
    {
      field: 'online',
      title: $t('nodeMonitor.state'),
      width: 160,
      slots: { default: 'state' },
    },
    {
      field: 'latest.sampledAt',
      title: $t('nodeMonitor.sampled'),
      width: 180,
      formatter: 'formatDateTime',
    },
    {
      field: 'networkSentPeakBps',
      title: `${$t('nodeMonitor.peak')} (Mbps)`,
      width: 210,
      formatter: ({ cellValue }) => monitorValue(cellValue, 1_000_000),
    },
    {
      field: 'latest.cpuPercent',
      title: `${$t('nodeMonitor.cpu')} (%)`,
      width: 150,
      formatter: ({ cellValue }) => monitorValue(cellValue),
    },
    {
      field: 'latest.loadOne',
      title: $t('nodeMonitor.load'),
      width: 150,
      formatter: ({ cellValue }) => monitorValue(cellValue),
    },
    {
      field: 'latest.connections',
      title: $t('nodeMonitor.connections'),
      width: 150,
      formatter: ({ cellValue }) => monitorValue(cellValue, 1, 0),
    },
    {
      field: 'businessBytesOut',
      title: `${$t('nodeMonitor.traffic')} (GiB)`,
      width: 190,
      formatter: ({ cellValue }) => monitorValue(cellValue, 1_073_741_824),
    },
    {
      field: 'businessPeakBps',
      title: `${$t('nodeMonitor.businessPeak')} (Mbps)`,
      width: 210,
      formatter: ({ cellValue }) => monitorValue(cellValue, 1_000_000),
    },
    {
      field: 'businessSampledAt',
      title: $t('nodeMonitor.businessSampled'),
      width: 180,
      formatter: 'formatDateTime',
    },
    {
      field: 'actions',
      title: $t('cdn.actions'),
      width: 100,
      fixed: 'right',
      slots: { default: 'actions' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      { fieldName: 'id', component: 'Input', label: $t('cdn.id') },
      { fieldName: 'name', component: 'Input', label: $t('cdn.name') },
      { fieldName: 'ip', component: 'Input', label: $t('nodes.mainIp') },
      {
        fieldName: 'area_id',
        componentProps: { load: fetchAreaOptions },
        component: 'CdnEntitySelect',
        label: $t('nodes.areaId'),
      },
      {
        fieldName: 'rank_by',
        component: 'Select',
        label: $t('nodeMonitor.ranking'),
        defaultValue: 'bandwidth',
        componentProps: {
          options: [
            { value: 'bandwidth', label: $t('nodeMonitor.peak') },
            { value: 'cpu', label: $t('nodeMonitor.cpu') },
            { value: 'load', label: $t('nodeMonitor.load') },
            { value: 'connections', label: $t('nodeMonitor.connections') },
          ],
        },
      },
      {
        fieldName: 'period',
        component: 'Select',
        label: $t('nodeMonitor.period'),
        defaultValue: 5,
        componentProps: {
          options: [
            ...[5, 10, 30, 60].map((value) => ({
              value,
              label: $t('nodeMonitor.minutes', { value }),
            })),
            { value: 'custom', label: $t('nodeMonitor.custom') },
          ],
        },
      },
      {
        fieldName: 'customRange',
        component: 'RangePicker',
        label: $t('nodeMonitor.custom'),
        componentProps: { showTime: true, inputReadOnly: false },
        dependencies: {
          triggerFields: ['period'],
          show: (values) => values.period === 'custom',
        },
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({ connectedComponent: Detail });
const { pause, resume } = useIntervalFn(() => {
  void grid.reload();
}, 30_000);
onActivated(resume);
onDeactivated(pause);
function inspect(row: NodeMonitorRow) {
  drawer.setData({
    nodeId: row.nodeId,
    rangeMinutes: rangeMinutes.value,
    start: rangeMinutes.value ? undefined : start.value,
    end: rangeMinutes.value ? undefined : end.value,
  });
  drawer.open();
}
</script>
<template>
  <Page auto-content-height>
    <a-alert class="mb-3" type="info" :message="$t('nodeMonitor.source')" />
    <a-alert
      v-if="error"
      class="mb-3"
      type="error"
      :message="error"
      data-testid="monitor-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('nodeMonitor.title')" data-testid="monitor-grid">
      <template #state="{ row }">
        <a-tag :color="row.online ? 'green' : 'red'">
          {{
            row.online
              ? $t('nodeMonitor.online')
              : row.pendingSync
                ? $t('nodeMonitor.offlinePending')
                : $t('nodeMonitor.offline')
          }}
        </a-tag>
        <a-tag v-if="row.online && row.pendingSync" color="orange">
          {{ $t('nodeMonitor.pending') }}
        </a-tag>
        <a-tag v-if="!row.latest">{{ $t('nodeMonitor.noSamples') }}</a-tag>
      </template>
      <template #actions="{ row }">
        <a-button type="link" @click="inspect(row)">
          {{ $t('nodeMonitor.metrics') }}
        </a-button>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
