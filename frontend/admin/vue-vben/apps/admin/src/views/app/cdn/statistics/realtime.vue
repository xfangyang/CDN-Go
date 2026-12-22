<script setup lang="ts">
import type {
  SeriesFilter,
  SeriesRange,
  TrafficPointData,
  TrafficTab,
} from '#/api';

import { computed, ref } from 'vue';

import { Page } from '@vben/common-ui';

import {
  amountText,
  averageText,
  bandwidthAmount,
  byteAmount,
  countText,
  dateTimeText,
  percentText,
  seriesRanges,
  trafficCharts,
  useStatisticsZone,
  useTrafficSeries,
} from '#/api';
import { $t } from '#/locales';

import ChartCard from './chart-card.vue';
import RangeBar from './range-bar.vue';
import StatTiles from './stat-tiles.vue';

// M8-02 / §9.17：网站实时监控（基础数据、质量监控、回源监控）。
const range = ref<SeriesRange>('H1');
const custom = ref<{ from: string; to: string }>();
const tab = ref<TrafficTab>('basic');
const hostInput = ref('');
const portInput = ref<number>();
const applied = ref<{ host?: string; port?: number }>({});
const filter = computed<SeriesFilter>(() => ({
  ...applied.value,
  custom: custom.value,
  range: range.value,
}));
const series = useTrafficSeries(filter);
const zone = useStatisticsZone();

function search() {
  applied.value = {
    host: hostInput.value.trim(),
    port: portInput.value || undefined,
  };
}
function refresh() {
  search();
  void series.refetch();
}

const data = computed(() => series.data.value);
const points = computed(() => data.value?.points ?? []);
const times = computed(() => points.value.map((point) => point.time ?? ''));
const step = computed(() => data.value?.stepSeconds || 60);
// 没有任何请求时显示空态，不画全 0 的线冒充数据。R-STAT-01
const empty = computed(() => !Number(data.value?.total?.requests ?? 0));
const charts = computed(() =>
  trafficCharts(tab.value, points.value, step.value),
);

const tiles = computed(() => {
  const total: TrafficPointData = data.value?.total ?? {};
  const label = (key: string) => $t(`statistics.tile.${key}`);
  const number = (value?: string) => countText(Number(value ?? 0));
  if (tab.value === 'basic') {
    const seconds =
      (Date.parse(data.value?.to ?? '') - Date.parse(data.value?.from ?? '')) /
        1000 || 0;
    return [
      {
        label: label('peakBandwidth'),
        value: amountText(bandwidthAmount(total.bandwidthBps)),
      },
      { label: label('traffic'), value: amountText(byteAmount(total.bytes)) },
      { label: label('requests'), value: number(total.requests) },
      {
        label: label('averageQps'),
        value: seconds ? countText(Number(total.requests ?? 0) / seconds) : '-',
      },
    ];
  }
  if (tab.value === 'quality') {
    const share = (value?: string) => percentText(value, total.requests);
    return [
      {
        label: label('requestHitRate'),
        value: share(total.hits),
      },
      {
        label: label('byteHitRate'),
        value: percentText(total.hitBytes, total.bytes),
      },
      {
        label: label('responseTime'),
        value: averageText(total.responseSeconds, total.requests),
      },
      {
        label: label('status2xx'),
        note: share(total.status2xx),
        value: number(total.status2xx),
      },
      {
        label: label('status3xx'),
        note: share(total.status3xx),
        value: number(total.status3xx),
      },
      {
        label: label('status4xx'),
        note: share(total.status4xx),
        value: number(total.status4xx),
      },
      {
        label: label('status5xx'),
        note: share(total.status5xx),
        value: number(total.status5xx),
      },
    ];
  }
  return [
    {
      label: label('originPeakBandwidth'),
      value: amountText(bandwidthAmount(total.originBandwidthBps)),
    },
    {
      label: label('originTraffic'),
      value: amountText(byteAmount(total.originBytes)),
    },
    { label: label('originRequests'), value: number(total.originRequests) },
    {
      label: label('originTime'),
      value: averageText(total.originSeconds, total.originRequests),
    },
  ];
});
</script>
<template>
  <Page>
    <a-card class="mb-3" size="small">
      <div class="flex flex-wrap items-center gap-3">
        <a-input
          v-model:value="hostInput"
          allow-clear
          class="!w-64"
          :placeholder="$t('statistics.filter.host')"
          @press-enter="search"
        />
        <a-input-number
          v-model:value="portInput"
          class="!w-36"
          :controls="false"
          :max="65535"
          :min="1"
          :placeholder="$t('statistics.filter.port')"
          @press-enter="search"
        />
        <RangeBar
          v-model:custom="custom"
          v-model:range="range"
          :ranges="seriesRanges"
        />
        <a-button type="primary" @click="refresh">
          {{ $t('statistics.filter.search') }}
        </a-button>
        <span class="text-muted-foreground ml-auto text-xs">
          {{ $t('statistics.dataTime') }}
          {{ dateTimeText(data?.dataTime, zone) || '-' }}
        </span>
      </div>
    </a-card>
    <a-alert
      v-if="series.isError.value"
      class="mb-3"
      type="error"
      :message="$t('statistics.loadError')"
    />
    <a-alert
      v-else-if="data && !data.available"
      class="mb-3"
      type="warning"
      :message="$t('statistics.logsUnavailable')"
    />
    <a-tabs v-model:active-key="tab">
      <a-tab-pane key="basic" :tab="$t('statistics.tab.basic')" />
      <a-tab-pane key="quality" :tab="$t('statistics.tab.quality')" />
      <a-tab-pane key="origin" :tab="$t('statistics.tab.origin')" />
    </a-tabs>
    <a-spin :spinning="series.isPending.value && series.isFetching.value">
      <StatTiles class="mb-3" :tiles="tiles" />
      <div class="grid gap-3 xl:grid-cols-2">
        <ChartCard
          v-for="chart in charts"
          :key="chart.key"
          :chart="chart"
          :empty="empty"
          :step-seconds="step"
          :time-zone="zone"
          :times="times"
        />
      </div>
    </a-spin>
  </Page>
</template>
