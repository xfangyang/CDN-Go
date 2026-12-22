<script setup lang="ts">
import type { PortDimension, RankingFilter, RankingRange } from '#/api';

import { computed, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import {
  amountText,
  byteAmount,
  countText,
  logPaths,
  portDimensions,
  rankingLogQuery,
  rankingRanges,
  regionCode,
  regionName,
  statisticsByUser,
  usePortRanking,
} from '#/api';
import { $t } from '#/locales';

import RangeBar from './range-bar.vue';

// M8-04 / §9.17：端口数据分析。
const dimension = ref<PortDimension>('PORT');
const range = ref<RankingRange>('M5');
const custom = ref<{ from: string; to: string }>();
const keywordInput = ref('');
const portInput = ref<number>();
const userInput = ref<number>();
const applied = ref<{ keyword?: string; port?: number; userId?: string }>({});
const filter = computed<RankingFilter>(() => ({
  custom: custom.value,
  keyword:
    dimension.value === 'COUNTRY'
      ? regionCode(applied.value.keyword ?? '')
      : applied.value.keyword,
  port: applied.value.port,
  range: range.value,
  userId: applied.value.userId,
}));
const ranking = usePortRanking(dimension, filter);

function search() {
  applied.value = {
    keyword: keywordInput.value.trim(),
    port: portInput.value || undefined,
    userId: userInput.value ? String(userInput.value) : undefined,
  };
}
function refresh() {
  search();
  void ranking.refetch();
}

const columns = computed(() => [
  { key: 'rank', title: $t('statistics.column.rank'), width: 72 },
  { key: 'name', title: $t(`statistics.dimension.${dimension.value}`) },
  ...(statisticsByUser
    ? [{ key: 'owner', title: $t('statistics.column.owner'), width: 110 }]
    : []),
  {
    key: 'connections',
    title: $t('statistics.column.connections'),
    width: 130,
  },
  { key: 'bytesOut', title: $t('statistics.column.bytesOut'), width: 140 },
  { key: 'bytesIn', title: $t('statistics.column.bytesIn'), width: 140 },
  // 会话日志只能按端口或客户端地址查。
  ...(dimension.value === 'PORT' || dimension.value === 'IP'
    ? [{ key: 'logs', title: $t('statistics.log.column.action'), width: 100 }]
    : []),
]);

const router = useRouter();

const rows = computed(() =>
  (ranking.data.value?.items ?? []).map((item, index) => {
    let name = item.key ?? '';
    if (dimension.value === 'PORT') {
      name = `${item.port} ${item.protocol ?? ''}`;
    }
    if (dimension.value === 'COUNTRY') name = regionName(name);
    return {
      bytesIn: amountText(byteAmount(item.bytesIn)),
      bytesOut: amountText(byteAmount(item.bytesOut)),
      connections: countText(Number(item.connections ?? 0)),
      id: index,
      logs: rankingLogQuery('STREAM', dimension.value, item, {
        from: ranking.data.value?.from,
        to: ranking.data.value?.to,
      }),
      name,
      owner: Number(item.userId ?? 0) ? `#${item.userId}` : '-',
      rank: index + 1,
    };
  }),
);
</script>
<template>
  <Page>
    <a-card>
      <a-tabs v-model:active-key="dimension">
        <a-tab-pane
          v-for="value in portDimensions"
          :key="value"
          :tab="$t(`statistics.dimension.${value}`)"
        />
      </a-tabs>
      <div class="mb-3 flex flex-wrap items-center gap-3">
        <RangeBar
          v-model:custom="custom"
          v-model:range="range"
          :ranges="rankingRanges"
        />
        <a-input-number
          v-model:value="portInput"
          class="!w-36"
          :controls="false"
          :max="65535"
          :min="1"
          :placeholder="$t('statistics.filter.port')"
          @press-enter="search"
        />
        <a-input
          v-model:value="keywordInput"
          allow-clear
          class="!w-56"
          :placeholder="
            dimension === 'IP'
              ? $t('statistics.filter.ipKeyword')
              : $t('statistics.filter.keyword')
          "
          @press-enter="search"
        />
        <a-input-number
          v-if="statisticsByUser"
          v-model:value="userInput"
          class="!w-32"
          :controls="false"
          :min="1"
          :placeholder="$t('statistics.filter.userId')"
          @press-enter="search"
        />
        <a-button type="primary" @click="refresh">
          {{ $t('statistics.filter.search') }}
        </a-button>
      </div>
      <a-alert
        v-if="ranking.isError.value"
        type="error"
        :message="$t('statistics.loadError')"
      />
      <a-empty
        v-else-if="ranking.data.value && !ranking.data.value.available"
        :description="$t('statistics.logsUnavailable')"
      />
      <a-table
        v-else
        :columns="columns"
        :data-source="rows"
        :loading="ranking.isFetching.value && ranking.isPending.value"
        :pagination="{ hideOnSinglePage: true, pageSize: 20 }"
        :scroll="{ x: 760 }"
        row-key="id"
        size="middle"
      >
        <template #bodyCell="{ column, record }">
          <span v-if="column.key === 'name'" class="break-all">
            {{ record.name }}
          </span>
          <template v-else-if="column.key === 'logs'">
            <a-button
              v-if="record.logs"
              class="!px-0"
              type="link"
              @click="
                router.push({ path: logPaths.STREAM, query: record.logs })
              "
            >
              {{ $t('statistics.log.viewLogs') }}
            </a-button>
            <span v-else>-</span>
          </template>
          <template v-else>{{ record[column.key as 'rank'] }}</template>
        </template>
      </a-table>
    </a-card>
  </Page>
</template>
