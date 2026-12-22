<script setup lang="ts">
import type { OverviewRange } from '#/api';

import { computed, ref } from 'vue';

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
      amount: bandwidthAmount(now?.peakBandwidthBps),
      move: change(now?.peakBandwidthBps, before?.peakBandwidthBps),
    },
    {
      key: 'requests',
      amount: {
        value: String(now?.requests ?? 0),
        unit: $t('overview.times'),
      },
      move: change(now?.requests, before?.requests),
    },
    {
      key: 'bytes',
      amount: byteAmount(now?.bytes),
      move: change(now?.bytes, before?.bytes),
    },
    {
      key: 'bannedIps',
      amount: {
        value: String(now?.bannedIps ?? 0),
        unit: $t('overview.items'),
      },
      move: change(now?.bannedIps, before?.bannedIps),
    },
  ];
});
const versus = computed(() =>
  range.value === 'TODAY'
    ? $t('overview.versusYesterday')
    : $t('overview.versusPrevious'),
);
</script>
<template>
  <a-card :title="$t('overview.network')" data-testid="overview-network">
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
        <div
          v-for="figure in figures"
          :key="figure.key"
          class="bg-accent/40 rounded-lg px-4 py-3"
          :data-testid="`overview-network-${figure.key}`"
        >
          <div class="text-muted-foreground text-xs">
            {{ $t(`overview.metric.${figure.key}`) }}
          </div>
          <div class="mt-1">
            <span class="text-3xl font-semibold tracking-tight">
              {{ network.data.value ? figure.amount.value : '—' }}
            </span>
            <span class="text-muted-foreground ml-1 text-sm">
              {{ figure.amount.unit }}
            </span>
          </div>
          <div class="text-muted-foreground mt-1 text-xs">
            {{ versus }}
            <span
              :class="{
                'text-primary':
                  figure.move.kind === 'up' || figure.move.kind === 'new',
                'text-green-600': figure.move.kind === 'down',
              }"
            >
              <template v-if="figure.move.kind === 'up'">
                ↑ {{ figure.move.percent }}
              </template>
              <template v-else-if="figure.move.kind === 'down'">
                ↓ {{ figure.move.percent }}
              </template>
              <template v-else>
                {{ $t(`overview.move.${figure.move.kind}`) }}
              </template>
            </span>
          </div>
        </div>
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
