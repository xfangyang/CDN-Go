<script setup lang="ts">
import type { EchartsUIType } from '@vben/plugins/echarts';

import type { NodeMonitorMetricsResponse } from '#/api';

import { computed, ref, watch } from 'vue';

import { EchartsUI, useEcharts } from '@vben/plugins/echarts';

import { monitorPoints } from '#/api';
import { $t } from '#/locales';

const props = defineProps<{ data: NodeMonitorMetricsResponse }>();
const choice = ref('cpu');
const chart = ref<EchartsUIType>();
const { renderEcharts } = useEcharts(chart);
const options = computed(() => [
  { value: 'cpu', label: $t('nodeMonitor.cpu') },
  { value: 'load', label: $t('nodeMonitor.load') },
  { value: 'connections', label: $t('nodeMonitor.connections') },
  { value: 'tx', label: $t('nodeMonitor.tx') },
  { value: 'rx', label: $t('nodeMonitor.rx') },
  { value: 'memory', label: $t('nodeMonitor.memory') },
  { value: 'disk', label: $t('nodeMonitor.disk') },
  { value: 'business', label: $t('nodeMonitor.businessBandwidth') },
]);
const points = computed(() =>
  choice.value === 'business'
    ? monitorPoints(
        (props.data.minutes ?? []).map((m) => ({
          time: m.minute,
          value:
            m.bandwidthBps === undefined
              ? undefined
              : m.bandwidthBps / 1_000_000,
        })),
      )
    : monitorPoints(
        (props.data.samples ?? []).map((s) => {
          let value: number | undefined;
          switch (choice.value) {
            case 'connections': {
              value =
                s.connections === undefined ? undefined : Number(s.connections);
              break;
            }
            case 'cpu': {
              value = s.cpuPercent;
              break;
            }
            case 'disk': {
              value =
                s.diskUsedBytes === undefined
                  ? undefined
                  : Number(s.diskUsedBytes) / 1_073_741_824;
              break;
            }
            case 'load': {
              value = s.loadOne;
              break;
            }
            case 'memory': {
              value =
                s.memoryUsedBytes === undefined
                  ? undefined
                  : Number(s.memoryUsedBytes) / 1_073_741_824;
              break;
            }
            case 'rx': {
              value =
                s.networkReceivedBps === undefined
                  ? undefined
                  : s.networkReceivedBps / 1_000_000;
              break;
            }
            case 'tx': {
              value =
                s.networkSentBps === undefined
                  ? undefined
                  : s.networkSentBps / 1_000_000;
              break;
            }
          }
          return { time: s.sampledAt, value };
        }),
      ),
);
watch(
  [points, chart],
  () => {
    if (chart.value && points.value.some((point) => point[1] !== null))
      void renderEcharts({
        animation: false,
        tooltip: { trigger: 'axis', renderMode: 'richText' },
        xAxis: { type: 'time' },
        yAxis: {
          type: 'value',
          name:
            (
              {
                cpu: '%',
                memory: 'GiB',
                disk: 'GiB',
                business: 'Mbps',
                tx: 'Mbps',
                rx: 'Mbps',
              } as Record<string, string>
            )[choice.value] ?? '',
        },
        series: [
          {
            type: 'line',
            connectNulls: false,
            showSymbol: false,
            data: points.value,
          },
        ],
      });
  },
  { flush: 'post', immediate: true },
);
</script>
<template>
  <a-select
    v-model:value="choice"
    :options="options"
    class="mb-4 w-64"
    :aria-label="$t('nodeMonitor.metric')"
  />
  <a-empty
    v-if="!points.some((p) => p[1] !== null)"
    :description="$t('nodeMonitor.noSamples')"
    data-testid="monitor-chart-empty"
  />
  <EchartsUI
    v-show="points.some((p) => p[1] !== null)"
    ref="chart"
    height="360px"
    data-testid="monitor-chart"
  />
</template>
