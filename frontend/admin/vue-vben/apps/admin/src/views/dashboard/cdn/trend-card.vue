<script setup lang="ts">
import type { EchartsUIType } from '@vben/plugins/echarts';

import type { OverviewMetric, OverviewRange } from '#/api';

import { computed, ref, watch } from 'vue';

import { CardTitle } from '@vben/icons/cdn';
import { EchartsUI, useEcharts } from '@vben/plugins/echarts';

import { overviewMetrics, trendOption, useOverviewNetwork } from '#/api';
import { $t } from '#/locales';

import RangeSwitch from './range-switch.vue';

const props = defineProps<{ timeZone?: string }>();

const range = ref<OverviewRange>('TODAY');
const custom = ref<{ from: string; to: string }>();
const metric = ref<OverviewMetric>('bandwidth');
const network = useOverviewNetwork(range, custom);
const chart = ref<EchartsUIType>();
const { renderEcharts } = useEcharts(chart);

const options = computed(() =>
  overviewMetrics.map((value) => ({
    label: $t(`overview.trendMetric.${value}`),
    value,
  })),
);
// 没有任何数据时显示空态，不画一条全 0 的线冒充数据。R-STAT-01
const empty = computed(() => {
  const data = network.data.value;
  if (!data) return true;
  return metric.value === 'bannedIps'
    ? !Number(data.current?.bannedIps ?? 0)
    : !data.dataTime;
});

watch(
  [() => network.data.value, metric, () => props.timeZone, empty],
  () => {
    const data = network.data.value;
    if (!data || empty.value) return;
    void renderEcharts(
      trendOption(
        data.points ?? [],
        metric.value,
        data.stepSeconds ?? 60,
        props.timeZone || 'Asia/Shanghai',
        $t(`overview.trendMetric.${metric.value}`),
      ),
    );
  },
  { flush: 'post', immediate: true },
);
</script>
<template>
  <a-card data-testid="overview-trend">
    <template #title>
      <CardTitle icon="trend" tone="violet">
        {{ $t('overview.trends') }}
      </CardTitle>
    </template>
    <template #extra>
      <RangeSwitch v-model="range" v-model:custom="custom" />
    </template>
    <a-segmented v-model:value="metric" :options="options" class="mb-3" />
    <a-alert
      v-if="network.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <template v-else>
      <a-empty
        v-if="empty"
        class="!my-0 flex h-64 flex-col items-center justify-center"
        :description="$t('overview.noTraffic')"
      />
      <EchartsUI v-show="!empty" ref="chart" height="256px" />
    </template>
  </a-card>
</template>
