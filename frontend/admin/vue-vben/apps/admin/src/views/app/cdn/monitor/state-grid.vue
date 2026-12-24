<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnMonitorSwitchLog, CdnMonitorTarget } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideEye } from '@vben/icons';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchMonitorSwitchLog,
  fetchMonitorSwitchLogs,
  fetchMonitorTarget,
  fetchMonitorTargets,
  monitorDNSStatusName,
  monitorEventName,
  monitorReasons,
  monitorStateColor,
  monitorStateName,
  monitorValueName,
  PaginationQuery,
} from '#/api';
import { $t } from '#/locales';
import { fetchNodeOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

const props = defineProps<{ kind: 'switchLogs' | 'targets' }>();
type Row = Partial<CdnMonitorSwitchLog & CdnMonitorTarget>;
const detailError = ref('');
const error = ref('');
const selected = ref<Row>();
let version = 0;
const fields =
  props.kind === 'targets'
    ? [
        'id',
        'nodeId',
        'nodeIpId',
        'nodeName',
        'ip',
        'policyId',
        'state',
        'consecutiveFailures',
        'consecutiveSuccesses',
        'pauseReasons',
        'desiredPaused',
        'appliedPaused',
        'pending',
        'dnsStatus',
        'lastError',
        'policyVersion',
        'assignmentVersion',
        'roundId',
      ]
    : [
        'id',
        'targetId',
        'nodeId',
        'nodeIpId',
        'ip',
        'event',
        'pauseReasons',
        'desiredPaused',
        'dnsStatus',
        'errorCode',
        'lineGroupIds',
        'dnsTaskIds',
      ];
const dates =
  props.kind === 'targets'
    ? ['deadline', 'judgedAt']
    : ['createdAt', 'updatedAt'];
const columns: VxeGridProps<Row>['columns'] = [
  ...fields.map((field) => ({
    field,
    title: $t(`monitor.fields.${field}`),
    minWidth:
      field === 'ip' || field === 'lastError' || field === 'errorCode'
        ? 200
        : 140,
    slots: { default: 'value' },
  })),
  ...dates.map((field) => ({
    field,
    title: $t(`monitor.fields.${field}`),
    formatter: 'formatDateTime',
    width: 180,
  })),
  {
    field: 'actions',
    title: $t('cdn.actions'),
    fixed: 'right',
    width: 90,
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
            return props.kind === 'targets'
              ? await fetchMonitorTargets(query)
              : await fetchMonitorSwitchLogs(query);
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
        fieldName: 'node_id',
        componentProps: { load: fetchNodeOptions },
        component: 'CdnEntitySelect',
        label: $t('monitor.fields.nodeId'),
      },
      ...(props.kind === 'targets'
        ? [
            {
              fieldName: 'node_ip_id',
              component: 'Input' as const,
              label: $t('monitor.fields.nodeIpId'),
            },
            {
              fieldName: 'state__eq',
              component: 'Select' as const,
              label: $t('monitor.fields.state'),
              componentProps: {
                'data-testid': 'monitor-state-filter',
                allowClear: true,
                options: [
                  'UNCONFIGURED',
                  'WAITING',
                  'INSUFFICIENT_POINTS',
                  'JUDGED_FAILED',
                  'HEALTHY',
                ].map((value) => ({ value, label: monitorStateName(value) })),
              },
            },
          ]
        : [
            {
              fieldName: 'target_id',
              component: 'Input' as const,
              label: $t('monitor.fields.targetId'),
            },
          ]),
    ],
  },
});
const [Evidence, evidence] = useVbenVxeGrid({
  gridOptions: {
    pagerConfig: { enabled: false },
    toolbarConfig: {},
    columns: [
      'groupId',
      'name',
      'minimumValidPoints',
      'validPoints',
      'receivedResults',
      'failedResults',
      'failureRatio',
    ].map((field) => ({
      field,
      title: $t(`monitor.fields.${field}`),
      minWidth: 120,
    })),
  },
});
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    if (open) void load();
    else {
      version++;
      selected.value = undefined;
    }
  },
});
function inspect(row: Row) {
  drawer.setData({ id: row.id });
  drawer.open();
}
async function load() {
  const current = ++version;
  drawer.setState({ loading: true });
  selected.value = undefined;
  detailError.value = '';
  try {
    const id = drawer.getData<{ id: string }>().id;
    const row =
      props.kind === 'targets'
        ? await fetchMonitorTarget(id)
        : await fetchMonitorSwitchLog(id);
    if (current !== version) return;
    selected.value = row;
    evidence.setGridOptions({ data: (row as CdnMonitorTarget).groups || [] });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === version) detailError.value = $t('monitor.failed');
  } finally {
    if (current === version) drawer.setState({ loading: false });
  }
}
function display(row: Row, field: string) {
  const value = row[field as keyof Row];
  if (field === 'dnsStatus') return monitorDNSStatusName(String(value || ''));
  if (field === 'event') return monitorEventName(String(value || ''));
  if (field === 'state') return monitorStateName(String(value || ''));
  if (field === 'pauseReasons')
    return monitorReasons(value as string[] | undefined);
  if (field === 'desiredPaused' || field === 'appliedPaused')
    return value ? $t('monitor.paused') : $t('monitor.serving');
  if (field === 'pending')
    return $t(value ? 'monitor.pending' : 'monitor.settled');
  if (Array.isArray(value)) return value.join(', ') || '—';
  return monitorValueName(value);
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      type="info"
      :message="
        $t(kind === 'targets' ? 'monitor.targetsHint' : 'monitor.switchHint')
      "
      class="mb-4"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="monitor-state-error"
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
      <template #value="{ row, column }">
        <a-tag
          v-if="column.field === 'state'"
          :color="monitorStateColor(row.state)"
        >
          {{ monitorStateName(row.state) }}
        </a-tag>
        <template v-else>{{ display(row, column.field) }}</template>
      </template>
      <template #actions="{ row }">
        <a-button
          type="link"
          :icon="h(LucideEye)"
          :aria-label="$t('monitor.inspect')"
          data-testid="monitor-state-inspect"
          @click="inspect(row)"
        />
      </template>
    </Grid>
    <Drawer :title="$t('monitor.inspect')" class="w-[1000px]">
      <a-alert type="info" :message="$t('monitor.versionHint')" class="mb-4" />
      <a-alert
        v-if="detailError"
        type="error"
        :message="detailError"
        data-testid="monitor-detail-error"
      >
        <template #action>
          <a-button @click="load">
            {{ $t('monitor.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-descriptions
        v-if="selected"
        :column="1"
        bordered
        data-testid="monitor-state-detail"
      >
        <a-descriptions-item
          v-for="field in [...fields, ...dates]"
          :key="field"
          :label="$t(`monitor.fields.${field}`)"
        >
          {{ display(selected, field) }}
        </a-descriptions-item>
      </a-descriptions>
      <template v-if="kind === 'targets' && selected">
        <a-alert type="info" :message="$t('monitor.groupHint')" class="my-4" />
        <Evidence
          :table-title="$t('monitor.roundEvidence')"
          data-testid="monitor-round-evidence"
        />
      </template>
    </Drawer>
  </Page>
</template>
