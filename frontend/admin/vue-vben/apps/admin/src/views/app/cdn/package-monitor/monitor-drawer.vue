<script setup lang="ts">
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { dateUtil } from '@vben/utils';

import { useAdminPackageMonitor, useAdminPackageUsageTimeZone } from '#/api';
import { $t } from '#/locales';

import {
  formatUsageBandwidth,
  usageDateTimeFormat,
} from '../package-usage/usage-fields';

const id = ref<string>();
const name = ref('');
const monitor = useAdminPackageMonitor(id);
const zone = useAdminPackageUsageTimeZone(id);
const summary = computed(() => monitor.data.value?.summary);
const nodes = computed(() => monitor.data.value?.nodes ?? []);
const [Drawer, drawer] = useVbenDrawer({
  onOpenChange(open) {
    if (!open) {
      id.value = undefined;
      return;
    }
    const item = drawer.getData<{ id: string; name: string }>();
    name.value = item.name;
    id.value = item.id;
  },
  showConfirmButton: false,
});
const columns = [
  { dataIndex: 'name', title: $t('packageUsage.node') },
  { dataIndex: 'ip', title: $t('packageUsage.nodeIP') },
  { dataIndex: 'connections', title: $t('packageUsage.connections') },
  { dataIndex: 'sampledAt', title: $t('packageUsage.sampledAt') },
  { dataIndex: 'bandwidthBps', title: $t('packageUsage.bandwidth') },
  { dataIndex: 'bandwidthMinute', title: $t('packageUsage.minute') },
];

function date(value?: string) {
  const timeZone = zone.data.value;
  return value && timeZone
    ? dateUtil.utc(value).tz(timeZone).format(usageDateTimeFormat)
    : $t('packageUsage.noData');
}
</script>

<template>
  <Drawer
    class="w-[min(940px,100vw)]"
    :cancel-text="$t('packageUsage.close')"
    :title="name || $t('packageUsage.monitorDetail')"
  >
    <a-alert
      v-if="id && monitor.isPending.value"
      :message="$t('packageUsage.loading')"
      data-testid="package-monitor-loading"
      type="info"
    />
    <a-alert
      v-else-if="monitor.isError.value"
      :message="$t('packageUsage.loadFailed')"
      data-testid="package-monitor-error"
      type="error"
    >
      <template #action>
        <a-button @click="monitor.refetch()">
          {{ $t('packageUsage.retry') }}
        </a-button>
      </template>
    </a-alert>
    <template v-else-if="summary">
      <a-space class="mb-3" wrap>
        <a-button
          :loading="monitor.isFetching.value"
          @click="monitor.refetch()"
        >
          {{ $t('packageUsage.refresh') }}
        </a-button>
        <span v-if="zone.data.value">
          {{ $t('packageUsage.timeZone', { timeZone: zone.data.value }) }}
        </span>
      </a-space>
      <a-alert
        v-if="zone.isError.value"
        class="mb-3"
        :message="$t('packageUsage.timeZoneFailed')"
        type="error"
      >
        <template #action>
          <a-button @click="zone.refetch()">
            {{ $t('packageUsage.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-descriptions bordered size="small" :column="{ xs: 1, md: 2 }">
        <a-descriptions-item :label="$t('packageUsage.connections')">
          <span data-testid="package-monitor-connections">
            {{ summary.connections ?? $t('packageUsage.noData') }}
          </span>
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packageUsage.connectionLimit')">
          {{ summary.connectionLimit || $t('packageUsage.unlimited') }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packageUsage.bandwidth')">
          <span data-testid="package-monitor-bandwidth">
            {{
              formatUsageBandwidth(summary.bandwidthBps) ??
              $t('packageUsage.noData')
            }}
          </span>
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packageUsage.bandwidthLimit')">
          {{
            !summary.bandwidthLimitBps || summary.bandwidthLimitBps === '0'
              ? $t('packageUsage.unlimited')
              : summary.bandwidthLimitBps
          }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packageUsage.minute')">
          <time
            v-if="summary.bandwidthMinute"
            :datetime="summary.bandwidthMinute"
          >
            {{ date(summary.bandwidthMinute) }}
          </time>
          <span v-else>{{ $t('packageUsage.noData') }}</span>
        </a-descriptions-item>
      </a-descriptions>
      <a-card class="mt-4" size="small" :title="$t('packageUsage.nodeSamples')">
        <a-empty
          v-if="nodes.length === 0"
          :description="$t('packageUsage.noNodes')"
        />
        <a-table
          v-else
          :columns="columns"
          :data-source="nodes"
          :pagination="{ pageSize: 10, hideOnSinglePage: true }"
          :scroll="{ x: 770 }"
          data-testid="package-monitor-nodes"
          row-key="id"
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'connections'">
              {{ record.connections ?? $t('packageUsage.noData') }}
            </template>
            <template v-else-if="column.dataIndex === 'bandwidthBps'">
              {{
                formatUsageBandwidth(record.bandwidthBps) ??
                $t('packageUsage.noData')
              }}
            </template>
            <template
              v-else-if="
                column.dataIndex === 'sampledAt' ||
                column.dataIndex === 'bandwidthMinute'
              "
            >
              {{ date(record[column.dataIndex]) }}
            </template>
          </template>
        </a-table>
      </a-card>
    </template>
    <a-empty
      v-else-if="id"
      data-testid="package-monitor-empty"
      :description="$t('packageUsage.noData')"
    />
  </Drawer>
</template>
