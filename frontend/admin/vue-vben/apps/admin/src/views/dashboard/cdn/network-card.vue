<script setup lang="ts">
import type { OverviewRange } from '#/api';

import { computed, ref } from 'vue';

import { CardTitle, IconChip, MetricTile, StatusPill } from '@vben/icons/cdn';

import {
  bandwidthAmount,
  byteAmount,
  change,
  dateTimeText,
  useOverviewNetwork,
} from '#/api';
import { $t } from '#/locales';

import RangeSwitch from './range-switch.vue';

defineProps<{ timeZone?: string }>();

const range = ref<OverviewRange>('TODAY');
const custom = ref<{ from: string; to: string }>();
const network = useOverviewNetwork(range, custom);

const figures = computed(() => {
  const now = network.data.value?.current;
  const before = network.data.value?.previous;
  return [
    {
      key: 'bandwidth',
      icon: 'gauge' as const,
      tone: 'blue' as const,
      amount: bandwidthAmount(now?.peakBandwidthBps),
      move: change(now?.peakBandwidthBps, before?.peakBandwidthBps),
    },
    {
      key: 'requests',
      icon: 'swap' as const,
      tone: 'cyan' as const,
      amount: {
        value: String(now?.requests ?? 0),
        unit: $t('overview.times'),
      },
      move: change(now?.requests, before?.requests),
    },
    {
      key: 'bytes',
      icon: 'bars' as const,
      tone: 'violet' as const,
      amount: byteAmount(now?.bytes),
      move: change(now?.bytes, before?.bytes),
    },
    {
      key: 'bannedIps',
      icon: 'lock' as const,
      tone: 'red' as const,
      amount: {
        value: String(now?.bannedIps ?? 0),
        unit: $t('overview.items'),
      },
      move: change(now?.bannedIps, before?.bannedIps),
    },
  ];
});
// 上升和新增用蓝色，下降用绿色，持平用灰色。
const moveTone = (kind: string) => {
  if (kind === 'down') return 'green';
  return kind === 'up' || kind === 'new' ? 'blue' : 'gray';
};
const versus = computed(() =>
  range.value === 'TODAY'
    ? $t('overview.versusYesterday')
    : $t('overview.versusPrevious'),
);
</script>
<template>
  <a-card data-testid="overview-network">
    <template #title>
      <CardTitle icon="globe" tone="blue">
        {{ $t('overview.network') }}
      </CardTitle>
    </template>
    <template #extra>
      <RangeSwitch v-model="range" v-model:custom="custom" />
    </template>
    <a-alert
      v-if="network.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <a-spin v-else :spinning="network.isFetching.value && !network.data.value">
      <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <MetricTile
          v-for="figure in figures"
          :key="figure.key"
          :icon="figure.icon"
          :tone="figure.tone"
          :data-testid="`overview-network-${figure.key}`"
        >
          <div class="text-muted-foreground flex items-center gap-2.5 text-sm">
            <IconChip :name="figure.icon" :tone="figure.tone" size="lg" solid />
            {{ $t(`overview.metric.${figure.key}`) }}
          </div>
          <div class="mt-2">
            <span class="text-3xl font-semibold tabular-nums tracking-tight">
              {{ network.data.value ? figure.amount.value : '—' }}
            </span>
            <span class="text-muted-foreground ml-1 text-sm">
              {{ figure.amount.unit }}
            </span>
          </div>
          <div
            class="text-muted-foreground mt-1 flex flex-wrap items-center gap-2 text-xs"
          >
            {{ versus }}
            <StatusPill :tone="moveTone(figure.move.kind)">
              <template v-if="figure.move.kind === 'up'">
                ↑ {{ figure.move.percent }}
              </template>
              <template v-else-if="figure.move.kind === 'down'">
                ↓ {{ figure.move.percent }}
              </template>
              <template v-else>
                {{ $t(`overview.move.${figure.move.kind}`) }}
              </template>
            </StatusPill>
          </div>
        </MetricTile>
      </div>
      <div class="text-muted-foreground mt-3 text-right text-xs">
        <template v-if="network.data.value?.dataTime">
          {{
            $t('overview.dataTime', {
              time: dateTimeText(network.data.value.dataTime, timeZone),
            })
          }}
        </template>
        <template v-else-if="network.data.value">
          {{ $t('overview.noTraffic') }}
        </template>
      </div>
    </a-spin>
  </a-card>
</template>
