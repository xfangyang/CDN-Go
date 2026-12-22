<script setup lang="ts">
import type {
  PortDimension,
  PortPointData,
  RankingFilter,
  SeriesFilter,
  SeriesRange,
} from '#/api';

import { computed, ref } from 'vue';

import { Page } from '@vben/common-ui';

import {
  amountText,
  bandwidthAmount,
  byteAmount,
  countText,
  dateTimeText,
  portCharts,
  seriesRanges,
  usePortRanking,
  usePortSeries,
  useStatisticsZone,
} from '#/api';
import { $t } from '#/locales';

import ChartCard from './chart-card.vue';
import RangeBar from './range-bar.vue';
import StatTiles from './stat-tiles.vue';

// M8-02 / §9.17：四层端口带宽流量与端口排行。
const range = ref<SeriesRange>('H1');
const custom = ref<{ from: string; to: string }>();
const portInput = ref<number>();
const port = ref<number>();
const filter = computed<SeriesFilter>(() => ({
  custom: custom.value,
  port: port.value,
  range: range.value,
}));
const series = usePortSeries(filter);
const zone = useStatisticsZone();

// 排行用与图表相同的起止时间。
const dimension = ref<PortDimension>('PORT');
const rankingFilter = computed<RankingFilter>(() => {
  const from = series.data.value?.from;
  const to = series.data.value?.to;
  return {
    custom: from && to ? { from, to } : undefined,
    port: port.value,
    range: 'CUSTOM',
  };
});
const ranking = usePortRanking(dimension, rankingFilter);

function search() {
  port.value = portInput.value || undefined;
}
function refresh() {
  search();
  void series.refetch();
}

const data = computed(() => series.data.value);
const points = computed(() => data.value?.points ?? []);
const times = computed(() => points.value.map((point) => point.time ?? ''));
const step = computed(() => data.value?.stepSeconds || 60);
const empty = computed(() => !Number(data.value?.total?.connections ?? 0));
const charts = computed(() => portCharts(points.value));
const tiles = computed(() => {
  const total: PortPointData = data.value?.total ?? {};
  const label = (key: string) => $t(`statistics.tile.${key}`);
  return [
    {
      label: label('peakBandwidth'),
      value: amountText(bandwidthAmount(total.bandwidthBps)),
    },
    {
      label: label('bytesOut'),
      value: amountText(byteAmount(total.bytesOut)),
    },
    { label: label('bytesIn'), value: amountText(byteAmount(total.bytesIn)) },
    {
      label: label('connections'),
      value: countText(Number(total.connections ?? 0)),
    },
  ];
});

const columns = computed(() =>
  [
    { key: 'name', title: $t('statistics.dimension.PORT') },
    { key: 'connections', title: $t('statistics.column.connections') },
    { key: 'bytesOut', title: $t('statistics.column.bytesOut') },
    { key: 'bytesIn', title: $t('statistics.column.bytesIn') },
  ].map((column) => ({ ...column, dataIndex: column.key })),
);
const rows = computed(() =>
  (ranking.data.value?.items ?? []).map((item, index) => ({
    bytesIn: amountText(byteAmount(item.bytesIn)),
    bytesOut: amountText(byteAmount(item.bytesOut)),
    connections: countText(Number(item.connections ?? 0)),
    id: index,
    name: `${item.port} ${item.protocol ?? ''}`,
  })),
);
</script>
<template>
  <Page>
    <a-card class="mb-3" size="small">
      <div class="flex flex-wrap items-center gap-3">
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
      <a-card :title="$t('statistics.portTop')" size="small">
        <a-table
          :columns="columns"
          :data-source="rows"
          :pagination="false"
          :scroll="{ y: 184 }"
          row-key="id"
          size="small"
        />
      </a-card>
    </div>
  </Page>
</template>
