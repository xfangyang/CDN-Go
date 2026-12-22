<script setup lang="ts">
import type { CustomRange } from '#/api';

import { computed } from 'vue';

import { $t } from '#/locales';

// R-STAT-07：快捷范围每次以当前时间计算；自定义需要起止时间都选好。
const props = defineProps<{ ranges: readonly string[] }>();
const range = defineModel<any>('range', { required: true });
const custom = defineModel<CustomRange | undefined>('custom');

const options = computed(() =>
  props.ranges.map((value) => ({
    label: $t(`statistics.range.${value}`),
    value,
  })),
);

function pick(dates: any) {
  if (!dates?.[0] || !dates?.[1]) return;
  custom.value = {
    from: dates[0].toDate().toISOString(),
    to: dates[1].toDate().toISOString(),
  };
}
</script>
<template>
  <div class="flex flex-wrap items-center gap-2">
    <a-segmented v-model:value="range" :options="options" />
    <a-range-picker v-if="range === 'CUSTOM'" show-time @change="pick" />
  </div>
</template>
