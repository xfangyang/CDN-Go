<script setup lang="ts">
import type { EchartsUIType } from '@vben/plugins/echarts';

import { ref, watch } from 'vue';

import { EchartsUI, useEcharts } from '@vben/plugins/echarts';

import { dailyOption } from '#/api';

const props = defineProps<{
  color: string;
  dates: string[];
  name: string;
  values: number[];
}>();
const chart = ref<EchartsUIType>();
const { renderEcharts } = useEcharts(chart);

watch(
  () => [props.dates, props.values],
  () => {
    void renderEcharts(
      dailyOption(props.dates, props.values, props.color, props.name),
    );
  },
  { flush: 'post', immediate: true },
);
</script>
<template>
  <EchartsUI ref="chart" height="144px" />
</template>
