<script setup lang="ts">
import { computed, ref } from 'vue';

import { moneyText, useOverviewOperations } from '#/api';
import { $t } from '#/locales';

import DailyChart from './daily-chart.vue';

const range = ref('D7');
const operations = useOverviewOperations(range);
const options = computed(() =>
  ['D7', 'D30', 'LAST_MONTH'].map((value) => ({
    label: $t(`overview.operationsRange.${value}`),
    value,
  })),
);
const colors = {
  packages: '#f5222d',
  recharge: '#fa8c16',
  registrations: '#1677ff',
};
const keys = ['registrations', 'packages', 'recharge'] as const;

// 没有权限的指标后端不返回，对应卡片整个不显示。
const series = computed(() => {
  const days = operations.data.value?.days ?? [];
  return keys
    .filter((key) => days.some((day) => day[key] !== undefined))
    .map((key) => {
      const values = days.map((day) => Number(day[key] ?? 0));
      const sum = values.reduce((total, value) => total + value, 0);
      return {
        color: colors[key],
        dates: days.map((day) => day.date ?? ''),
        empty: sum === 0,
        key,
        total: key === 'recharge' ? moneyText(sum.toFixed(6)) : String(sum),
        values,
      };
    });
});
</script>
<template>
  <a-card :title="$t('overview.operations')" data-testid="overview-operations">
    <template #extra>
      <a-segmented v-model:value="range" :options="options" />
    </template>
    <a-alert
      v-if="operations.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <a-spin v-else :spinning="operations.isPending.value">
      <div class="grid min-h-44 grid-cols-1 gap-4 md:grid-cols-3">
        <div
          v-for="item in series"
          :key="item.key"
          class="bg-accent/40 rounded-lg px-3 py-3"
          :data-testid="`overview-operation-${item.key}`"
        >
          <div class="flex items-baseline justify-between">
            <span class="text-muted-foreground text-xs">
              {{ $t(`overview.operation.${item.key}`) }}
            </span>
            <span class="text-xl font-semibold">{{ item.total }}</span>
          </div>
          <a-empty
            v-if="item.empty"
            class="!my-0 flex h-36 flex-col items-center justify-center"
            :image="false"
            :description="$t('overview.noData')"
          />
          <DailyChart
            v-else
            :color="item.color"
            :dates="item.dates"
            :name="$t(`overview.operation.${item.key}`)"
            :values="item.values"
          />
        </div>
      </div>
    </a-spin>
  </a-card>
</template>
