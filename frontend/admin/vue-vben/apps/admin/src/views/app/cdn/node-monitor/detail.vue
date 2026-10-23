<script setup lang="ts">
import type { NodeMonitorMetricsRequest } from '#/api';

import { ref, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useIntervalFn } from '@vueuse/core';

import { monitorValue, useNodeMonitorMetrics } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import Metrics from './metrics.vue';

const request = ref<NodeMonitorMetricsRequest>({
  nodeId: '',
  rangeMinutes: 5,
  start: undefined,
  end: undefined,
});
const open = ref(false);
const state = useNodeMonitorMetrics(request, open);
const { pause, resume } = useIntervalFn(
  () => {
    if (!state.isFetching.value) void state.refetch();
  },
  30_000,
  { immediate: false },
);
watch(state.error, (error) => {
  if (error) console.error(safeCdnRequestError(error));
});
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(value) {
    open.value = value;
    if (value) resume();
    else pause();
    if (value) request.value = drawer.getData<NodeMonitorMetricsRequest>();
  },
});
</script>
<template>
  <Drawer :title="$t('nodeMonitor.metrics')" class="w-[1000px]">
    <a-alert
      v-if="state.isFetching.value"
      type="info"
      :message="$t('nodeMonitor.loading')"
    />
    <a-alert
      v-if="state.isError.value"
      type="error"
      :message="$t('nodeMonitor.failed')"
      data-testid="monitor-detail-error"
    />
    <a-button class="my-3" @click="state.refetch()">
      {{ $t('cdn.retry') }}
    </a-button>
    <template v-if="state.data.value && !state.isError.value">
      <a-alert type="info" :message="$t('nodeMonitor.source')" class="mb-4" />
      <a-descriptions bordered :column="2">
        <a-descriptions-item
          :label="$t('nodeMonitor.sampled')"
          data-testid="monitor-sampled"
        >
          {{ state.data.value.node?.latest?.sampledAt ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('nodeMonitor.businessSampled')">
          {{ state.data.value.node?.businessSampledAt ?? '—' }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('cdn.name')">
          {{ state.data.value.node?.name }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('nodeMonitor.traffic')">
          {{
            monitorValue(state.data.value.node?.businessBytesOut, 1_073_741_824)
          }}
          GiB
        </a-descriptions-item>
        <a-descriptions-item :label="$t('nodeMonitor.businessPeak')">
          {{ monitorValue(state.data.value.node?.businessPeakBps, 1_000_000) }}
          Mbps
        </a-descriptions-item>
        <a-descriptions-item :label="$t('nodeMonitor.peak')">
          {{
            monitorValue(state.data.value.node?.networkSentPeakBps, 1_000_000)
          }}
          Mbps
        </a-descriptions-item>
      </a-descriptions>
      <Metrics class="mt-4" :data="state.data.value" />
    </template>
  </Drawer>
</template>
