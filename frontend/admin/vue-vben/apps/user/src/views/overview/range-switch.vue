<script setup lang="ts">
import type { OverviewRange } from '#/api';

import { computed } from 'vue';

import { $t } from '#/locales';

// R-OV-03：常用范围直接点选，其余放进“更多”；自定义需要起止时间。
const range = defineModel<OverviewRange>({ required: true });
const custom = defineModel<{ from: string; to: string } | undefined>('custom');

const main: OverviewRange[] = ['TODAY', 'YESTERDAY', 'D7', 'D30'];
const rest: OverviewRange[] = ['M5', 'M30', 'H1', 'CUSTOM'];
const options = computed(() =>
  main.map((value) => ({ label: $t(`overview.range.${value}`), value })),
);
const more = computed(() =>
  rest.map((value) => ({ label: $t(`overview.range.${value}`), value })),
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
    <a-select
      :value="rest.includes(range) ? range : undefined"
      class="w-28"
      :options="more"
      :placeholder="$t('overview.range.more')"
      @change="(value: any) => (range = value)"
    />
    <a-range-picker v-if="range === 'CUSTOM'" show-time @change="pick" />
  </div>
</template>
