<script setup lang="ts">
import { toRef } from 'vue';

import { useMyPackageMonitor, useUserDates } from '#/api';

import { formatUsageBandwidth } from './usage-fields';

const props = defineProps<{ id: string }>();
const monitor = useMyPackageMonitor(toRef(props, 'id'));
const { format } = useUserDates();
</script>

<template>
  <a-card class="mb-4" :title="$t('packageUsage.currentTitle')">
    <template #extra>
      <a-button
        v-if="monitor.data.value && !monitor.isError.value"
        :loading="monitor.isFetching.value"
        @click="monitor.refetch()"
      >
        {{ $t('packageUsage.refresh') }}
      </a-button>
    </template>
    <a-alert
      v-if="monitor.isPending.value"
      data-testid="my-package-monitor-loading"
      :message="$t('packageUsage.loading')"
      type="info"
    />
    <a-alert
      v-else-if="monitor.isError.value"
      data-testid="my-package-monitor-error"
      :message="$t('packageUsage.loadFailed')"
      type="error"
    >
      <template #action>
        <a-button @click="monitor.refetch()">
          {{ $t('packageUsage.retry') }}
        </a-button>
      </template>
    </a-alert>
    <a-descriptions
      v-else-if="monitor.data.value"
      :column="{ xs: 1, md: 2 }"
      bordered
      data-testid="my-package-monitor"
      size="small"
    >
      <a-descriptions-item :label="$t('packageUsage.connections')">
        <span data-testid="my-package-monitor-connections">
          {{ monitor.data.value.connections ?? $t('packageUsage.noData') }}
        </span>
      </a-descriptions-item>
      <a-descriptions-item :label="$t('packageUsage.connectionLimit')">
        {{ monitor.data.value.connectionLimit || $t('packageUsage.unlimited') }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('packageUsage.bandwidth')">
        <span data-testid="my-package-monitor-bandwidth">
          {{
            formatUsageBandwidth(monitor.data.value.bandwidthBps) ??
            $t('packageUsage.noData')
          }}
        </span>
      </a-descriptions-item>
      <a-descriptions-item :label="$t('packageUsage.bandwidthLimit')">
        {{
          !monitor.data.value.bandwidthLimitBps ||
          monitor.data.value.bandwidthLimitBps === '0'
            ? $t('packageUsage.unlimited')
            : monitor.data.value.bandwidthLimitBps
        }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('packageUsage.minute')">
        <time
          v-if="monitor.data.value.bandwidthMinute"
          :datetime="monitor.data.value.bandwidthMinute"
        >
          {{ format(monitor.data.value.bandwidthMinute) }}
        </time>
        <span v-else>{{ $t('packageUsage.noData') }}</span>
      </a-descriptions-item>
    </a-descriptions>
    <a-empty v-else :description="$t('packageUsage.noData')" />
  </a-card>
</template>
