<script setup lang="ts">
import type { LogFilter, LogKind, LogRange } from '#/api';

import { computed, ref } from 'vue';
import { useRoute } from 'vue-router';

import { notification } from 'ant-design-vue';

import {
  amountText,
  byteAmount,
  cacheStatuses,
  countText,
  dateTimeText,
  filterFromRoute,
  logPageWindow,
  logRanges,
  logsByUser,
  regionName,
  useCanDownloadLogs,
  useCreateLogDownload,
  useLogNodeOptions,
  useSiteLogs,
  useStatisticsZone,
} from '#/api';
import EntitySelect from '#/components/entity-select.vue';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';

import LogDetail from './log-detail.vue';
import RangeBar from './range-bar.vue';

// M8-04/05 / §9.17：三类日志的查询、高级搜索、详情与申请下载。
const props = defineProps<{ kind: LogKind }>();
const emit = defineEmits<{ requested: [] }>();

const initial = filterFromRoute(useRoute().query);
const range = ref<LogRange>(initial.range ?? 'H1');
const custom = ref(initial.custom);
const form = ref<Partial<LogFilter>>({ ...initial });
const applied = ref<Partial<LogFilter>>({ ...initial });
const page = ref({ page: 1, pageSize: 20 });
const filter = computed<LogFilter>(() => ({
  ...applied.value,
  custom: custom.value,
  range: range.value,
}));
const logs = useSiteLogs(props.kind, filter, page);
const create = useCreateLogDownload();
const canDownload = useCanDownloadLogs();
const nodeOptions = useLogNodeOptions();
const zone = useStatisticsZone();
const detail = ref<any>();
const detailOpen = ref(false);

function search() {
  applied.value = { ...form.value };
  page.value = { ...page.value, page: 1 };
}
function refresh() {
  search();
  void logs.refetch();
}
function clearRanked() {
  form.value = { ...form.value, dimension: undefined, value: undefined };
  search();
}
function changePage(current: number, pageSize: number) {
  page.value = {
    page: pageSize === page.value.pageSize ? current : 1,
    pageSize,
  };
}

async function requestDownload() {
  search();
  try {
    await create.mutateAsync({ filter: filter.value, kind: props.kind });
    notification.success({ message: $t('statistics.log.requested') });
    emit('requested');
  } catch (error: any) {
    console.error('log download request failed', error);
    notification.error({
      message: error?.message || $t('statistics.log.requestFailed'),
    });
  }
}

const total = computed(() => Number(logs.data.value?.total ?? 0));
const pagination = computed(() => ({
  current: page.value.page,
  onChange: changePage,
  pageSize: page.value.pageSize,
  pageSizeOptions: ['20', '50', '100'],
  showSizeChanger: true,
  total: Math.min(total.value, logPageWindow),
}));

const column = (key: string, width?: number, title?: string) => ({
  key,
  title: title ?? $t(`statistics.log.field.${key}`),
  width,
});
const columns = computed(() => {
  const shared = [column('time', 170), column('clientIp', 140)];
  const owner = logsByUser
    ? [column('nodeName', 140), column('userId', 80)]
    : [];
  const action = {
    ...column('action_', 70, $t('statistics.log.column.action')),
    fixed: 'right' as const,
  };
  if (props.kind === 'STREAM') {
    return [
      ...shared,
      column('region', 150),
      column('protocol', 70),
      column('serverPort', 80),
      column('bytesSent', 100),
      column('bytesReceived', 100),
      column('sessionTime', 90),
      column('upstreamAddr', 170),
      ...owner,
    ];
  }
  if (props.kind === 'WAF') {
    return [
      ...shared,
      column('host', 160),
      column('uri', 260),
      column('action', 80),
      column('module', 110),
      column('attackType', 110),
      column('location', 140),
      ...owner,
      action,
    ];
  }
  return [
    ...shared,
    column('region', 150),
    column('host', 160),
    column('method', 70),
    column('uri', 260),
    column('status', 80),
    column('cacheStatus', 90),
    column('bytesSent', 100),
    column('requestTime', 80),
    column('blockedBy', 80),
    ...owner,
    action,
  ];
});

// 表格按列宽合计滚动，列再多也不会把请求地址挤没。
const tableWidth = computed(() =>
  columns.value.reduce((sum, item) => sum + (item.width ?? 120), 0),
);

const rows = computed(() =>
  (logs.data.value?.items ?? []).map((entry, index) => ({
    bytesReceived: amountText(byteAmount(entry.bytesReceived)),
    bytesSent: amountText(byteAmount(entry.bytesSent)),
    entry,
    id: index,
    region: [regionName(entry.country ?? ''), entry.province]
      .filter(Boolean)
      .join(' '),
    requestTime: `${Number(entry.requestTime ?? 0)} s`,
    sessionTime: `${Number(entry.sessionTime ?? 0)} s`,
    time: dateTimeText(entry.time, zone.value),
    userId: Number(entry.userId ?? 0) ? `#${entry.userId}` : '-',
  })),
);

const value = (record: any, key: string) =>
  record[key] ?? record.entry[key] ?? '';

function statusColor(status: number) {
  if (status >= 500) return 'error';
  if (status >= 400) return 'warning';
  return 'success';
}

function show(record: any) {
  detail.value = record.entry;
  detailOpen.value = true;
}
</script>
<template>
  <div>
    <div class="mb-3 flex flex-wrap items-center gap-3">
      <RangeBar
        v-model:custom="custom"
        v-model:range="range"
        :ranges="logRanges"
      />
      <a-input
        v-if="kind !== 'STREAM'"
        v-model:value="form.host"
        allow-clear
        class="!w-52"
        :placeholder="$t('statistics.filter.host')"
        @press-enter="search"
      />
      <a-input
        v-if="kind !== 'STREAM'"
        v-model:value="form.uri"
        allow-clear
        class="!w-44"
        :placeholder="$t('statistics.log.filter.uri')"
        @press-enter="search"
      />
      <a-input
        v-model:value="form.clientIp"
        allow-clear
        class="!w-44"
        :placeholder="$t('statistics.filter.ipKeyword')"
        @press-enter="search"
      />
      <a-input-number
        v-if="kind === 'ACCESS'"
        v-model:value="form.status"
        class="!w-28"
        :controls="false"
        :max="999"
        :min="100"
        :placeholder="$t('statistics.log.field.status')"
        @press-enter="search"
      />
      <a-select
        v-if="kind === 'ACCESS'"
        v-model:value="form.cacheStatus"
        allow-clear
        class="!w-36"
        :options="cacheStatuses.map((item) => ({ label: item, value: item }))"
        :placeholder="$t('statistics.log.field.cacheStatus')"
      />
      <a-input-number
        v-if="kind === 'STREAM'"
        v-model:value="form.port"
        class="!w-28"
        :controls="false"
        :max="65535"
        :min="1"
        :placeholder="$t('statistics.filter.port')"
        @press-enter="search"
      />
      <a-input
        v-if="kind === 'WAF'"
        v-model:value="form.attackType"
        allow-clear
        class="!w-36"
        :placeholder="$t('statistics.log.field.attackType')"
        @press-enter="search"
      />
      <a-select
        v-if="kind === 'WAF'"
        v-model:value="form.action"
        allow-clear
        class="!w-32"
        :options="
          ['block', 'observe'].map((item) => ({
            label: $t(`statistics.log.action.${item}`),
            value: item,
          }))
        "
        :placeholder="$t('statistics.log.field.action')"
      />
      <a-select
        v-if="logsByUser"
        v-model:value="form.nodeId"
        allow-clear
        class="!w-40"
        :options="nodeOptions"
        :placeholder="$t('statistics.log.field.nodeName')"
      />
      <EntitySelect
        v-if="logsByUser"
        :load="fetchOwnerOptions"
        :placeholder="$t('statistics.filter.userId')"
        :value="form.userId"
        class="!w-48"
        @update:value="form.userId = $event"
      />
      <a-button type="primary" @click="refresh">
        {{ $t('statistics.filter.search') }}
      </a-button>
      <a-button
        v-if="canDownload"
        :loading="create.isPending.value"
        @click="requestDownload"
      >
        {{ $t('statistics.log.request') }}
      </a-button>
    </div>
    <div v-if="applied.value" class="mb-3">
      <a-tag closable color="processing" @close="clearRanked">
        {{ $t('statistics.log.fromRanking') }}
        {{ $t(`statistics.dimension.${applied.dimension}`) }} =
        {{ applied.value }}
      </a-tag>
    </div>
    <a-alert
      v-if="logs.isError.value"
      type="error"
      :message="
        (logs.error.value as any)?.message || $t('statistics.loadError')
      "
    />
    <a-empty
      v-else-if="logs.data.value && !logs.data.value.available"
      :description="$t('statistics.logsUnavailable')"
    />
    <template v-else>
      <a-table
        :columns="columns"
        :data-source="rows"
        :loading="logs.isFetching.value"
        :pagination="pagination"
        :scroll="{ x: tableWidth }"
        row-key="id"
        size="small"
      >
        <template #bodyCell="{ column: cell, record }">
          <template v-if="cell.key === 'uri'">
            <a-tooltip :title="record.entry.uri">
              <div class="w-60 truncate">{{ record.entry.uri }}</div>
            </a-tooltip>
          </template>
          <a-tag
            v-else-if="cell.key === 'status'"
            :color="statusColor(record.entry.status)"
          >
            {{ record.entry.status }}
          </a-tag>
          <a-tag
            v-else-if="cell.key === 'action'"
            :color="record.entry.action === 'block' ? 'error' : 'processing'"
          >
            {{ $t(`statistics.log.action.${record.entry.action}`) }}
          </a-tag>
          <a-button
            v-else-if="cell.key === 'action_'"
            class="!px-0"
            type="link"
            @click="show(record)"
          >
            {{ $t('statistics.log.view') }}
          </a-button>
          <span v-else class="break-all">
            {{ value(record, String(cell.key)) }}
          </span>
        </template>
      </a-table>
      <div v-if="total > logPageWindow" class="text-muted-foreground text-xs">
        {{ $t('statistics.log.tooMany', { total: countText(total) }) }}
      </div>
    </template>
    <LogDetail v-model:open="detailOpen" :entry="detail" :time-zone="zone" />
  </div>
</template>
