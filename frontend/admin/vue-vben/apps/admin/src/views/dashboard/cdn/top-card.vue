<script setup lang="ts">
import type { OverviewDimension } from '#/api';

import { computed, ref } from 'vue';

import { CardTitle } from '@vben/icons/cdn';

import {
  amountText,
  byteAmount,
  overviewDimensions,
  useOverviewTop,
} from '#/api';
import { $t } from '#/locales';

const dimension = ref<OverviewDimension>('DOMAIN');
const top = useOverviewTop(dimension);

const options = computed(() =>
  overviewDimensions.map((value) => ({
    label: $t(`overview.dimension.${value}`),
    value,
  })),
);
const columns = computed(() => [
  { key: 'name', title: $t(`overview.dimension.${dimension.value}`) },
  { key: 'requests', title: $t('overview.requests'), width: 90 },
  { key: 'bytes', title: $t('overview.bytesOut'), width: 110 },
]);
// 占比条以本榜请求数最多的一项为 100%。
const peak = computed(() =>
  Math.max(
    1,
    ...(top.data.value?.items ?? []).map((item) => Number(item.requests ?? 0)),
  ),
);
const medals = ['bg-[#e5484d]', 'bg-[#f08a1d]', 'bg-[#e6b422]'];
const rows = computed(() =>
  (top.data.value?.items ?? []).map((item, index) => {
    let name = item.key ?? '';
    if (dimension.value === 'DOMAIN') {
      name = name || `${$t('overview.unbound')}:${item.port}`;
    }
    if (dimension.value === 'COUNTRY' && name === '未知') {
      name = $t('overview.unknown');
    }
    return {
      id: index,
      rank: index + 1,
      share: Math.round((Number(item.requests ?? 0) / peak.value) * 100),
      name,
      owner: Number(item.userId ?? 0) ? item.userId : undefined,
      requests: item.requests ?? '0',
      bytes: amountText(byteAmount(item.bytes)),
    };
  }),
);
</script>
<template>
  <a-card data-testid="overview-top">
    <template #title>
      <CardTitle icon="trophy" tone="orange">
        {{ $t('overview.top') }}
      </CardTitle>
    </template>
    <template #extra>
      <span class="text-muted-foreground text-xs">
        {{ $t('overview.last30') }}
      </span>
    </template>
    <a-segmented v-model:value="dimension" :options="options" class="mb-3" />
    <a-alert
      v-if="top.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <a-empty
      v-else-if="top.data.value && !top.data.value.available"
      :description="$t('overview.logsUnavailable')"
    />
    <a-table
      v-else
      :columns="columns"
      :data-source="rows"
      :loading="top.isPending.value"
      :pagination="false"
      :scroll="{ y: 216 }"
      row-key="id"
      size="small"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'name'">
          <span
            class="mr-2 inline-flex size-[18px] items-center justify-center rounded text-[11px]"
            :class="
              record.rank <= medals.length
                ? [medals[record.rank - 1], 'text-white']
                : 'bg-accent text-muted-foreground'
            "
          >
            {{ record.rank }}
          </span>
          <span class="break-all">{{ record.name }}</span>
          <span v-if="record.owner" class="text-muted-foreground ml-1 text-xs">
            {{ $t('overview.owner', { id: record.owner }) }}
          </span>
        </template>
        <template v-else-if="column.key === 'requests'">
          <!-- 占比条贴在单元格底部，不增加行高 -->
          <div class="relative">
            {{ record.requests }}
            <div class="bg-accent absolute inset-x-0 -bottom-1.5 h-[3px]">
              <div
                class="bg-primary/60 h-full rounded-sm"
                :style="{ width: `${record.share}%` }"
              ></div>
            </div>
          </div>
        </template>
        <template v-else>{{ record[column.key as 'bytes'] }}</template>
      </template>
    </a-table>
  </a-card>
</template>
