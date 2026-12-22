<script setup lang="ts">
import type { RankingFilter, RankingRange, SiteDimension } from '#/api';

import { computed, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import {
  amountText,
  byteAmount,
  countText,
  logPaths,
  rankingLogQuery,
  rankingRanges,
  regionCode,
  regionName,
  siteDimensions,
  statisticsByUser,
  useSiteRanking,
} from '#/api';
import { $t } from '#/locales';

import RangeBar from './range-bar.vue';

// M8-03 / §9.17：网站数据分析排行。R-STAT-02、R-STAT-04～07。
const dimension = ref<SiteDimension>('DOMAIN');
const range = ref<RankingRange>('M5');
const custom = ref<{ from: string; to: string }>();
const keywordInput = ref('');
const userInput = ref<number>();
const applied = ref<{ keyword?: string; userId?: string }>({});
const filter = computed<RankingFilter>(() => ({
  custom: custom.value,
  keyword:
    dimension.value === 'COUNTRY'
      ? regionCode(applied.value.keyword ?? '')
      : applied.value.keyword,
  range: range.value,
  userId: applied.value.userId,
}));
const ranking = useSiteRanking(dimension, filter);

function search() {
  applied.value = {
    keyword: keywordInput.value.trim(),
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
  { key: 'requests', title: $t('statistics.column.requests'), width: 130 },
  { key: 'bytes', title: $t('statistics.column.bytesOut'), width: 140 },
  { key: 'origin', title: $t('statistics.column.originBytes'), width: 140 },
  { key: 'logs', title: $t('statistics.log.column.action'), width: 100 },
]);

const router = useRouter();

const rows = computed(() =>
  (ranking.data.value?.items ?? []).map((item, index) => {
    let name = item.key ?? '';
    if (dimension.value === 'DOMAIN' && !name) {
      name = `${$t('statistics.unbound')}:${item.port}`;
    }
    if (dimension.value === 'COUNTRY') name = regionName(name);
    return {
      bytes: amountText(byteAmount(item.bytes)),
      id: index,
      logs: rankingLogQuery('ACCESS', dimension.value, item, {
        from: ranking.data.value?.from,
        to: ranking.data.value?.to,
      }),
      name,
      origin: amountText(byteAmount(item.originBytes)),
      owner: Number(item.userId ?? 0) ? `#${item.userId}` : '-',
      rank: index + 1,
      requests: countText(Number(item.requests ?? 0)),
    };
  }),
);
</script>
<template>
  <Page>
    <a-card>
      <a-tabs v-model:active-key="dimension">
        <a-tab-pane
          v-for="value in siteDimensions"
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
                router.push({ path: logPaths.ACCESS, query: record.logs })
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
