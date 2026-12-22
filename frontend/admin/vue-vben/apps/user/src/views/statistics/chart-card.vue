<script setup lang="ts">
import type { EchartsUIType } from '@vben/plugins/echarts';

import type { Chart } from '#/api';

import { ref, watch } from 'vue';

import { EchartsUI, useEcharts } from '@vben/plugins/echarts';

import { statChartOption } from '#/api';
import { $t } from '#/locales';

const props = defineProps<{
  chart: Chart;
  empty: boolean;
  stepSeconds: number;
  times: string[];
  timeZone: string;
}>();

const element = ref<EchartsUIType>();
const { renderEcharts } = useEcharts(element);

watch(
  () => [props.chart, props.times, props.empty],
  () => {
    if (props.empty) return;
    void renderEcharts(
      statChartOption(
        props.chart,
        props.times,
        props.stepSeconds,
        props.timeZone,
        (name) => $t(`statistics.series.${name}`),
      ),
    );
  },
  { flush: 'post', immediate: true },
);
</script>
<template>
  <a-card :title="$t(`statistics.chart.${chart.key}`)" size="small">
    <a-empty
      v-if="empty"
      class="!my-0 flex h-56 flex-col items-center justify-center"
      :description="$t('statistics.noData')"
    />
    <EchartsUI v-show="!empty" ref="element" height="224px" />
  </a-card>
</template>
