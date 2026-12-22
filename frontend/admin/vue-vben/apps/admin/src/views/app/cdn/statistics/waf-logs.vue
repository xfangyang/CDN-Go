<script setup lang="ts">
import type { EchartsUIType } from '@vben/plugins/echarts';

import type { LogFilter, LogRange } from '#/api';

import { computed, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { Page } from '@vben/common-ui';
import { EchartsUI, useEcharts } from '@vben/plugins/echarts';

import {
  countText,
  filterFromRoute,
  logRanges,
  logsByUser,
  useStatisticsZone,
  useWafSummary,
  wafTrendOption,
} from '#/api';
import { $t } from '#/locales';

import LogDownloads from './log-downloads.vue';
import LogTable from './log-table.vue';
import RangeBar from './range-bar.vue';

// M8-05 / §9.17、R-WAF-05：WAF 安全概览与日志明细。
const tab = ref(useRoute().query.host ? 'search' : 'overview');
const initial = filterFromRoute(useRoute().query);
const range = ref<LogRange>('H24');
const custom = ref(initial.custom);
const hostInput = ref(initial.host ?? '');
const userInput = ref(initial.userId ?? '');
const applied = ref({ host: initial.host, userId: initial.userId });
const filter = computed<LogFilter>(() => ({
  ...applied.value,
  custom: custom.value,
  range: range.value,
}));
const summary = useWafSummary(filter);
const zone = useStatisticsZone();

function search() {
  applied.value = { host: hostInput.value, userId: userInput.value };
  void summary.refetch();
}

const tiles = computed(() =>
  (
    [
      ['total', summary.data.value?.total],
      ['blocked', summary.data.value?.blocked],
      ['observed', summary.data.value?.observed],
      ['autoBans', summary.data.value?.autoBans],
      ['clientIps', summary.data.value?.clientIps],
    ] as const
  ).map(([name, value]) => ({
    label: $t(`statistics.log.waf.${name}`),
    value: countText(Number(value ?? 0)),
  })),
);

const types = computed(() => {
  const total = Number(summary.data.value?.total ?? 0);
  return (summary.data.value?.types ?? []).map((item) => ({
    count: countText(Number(item.count ?? 0)),
    name: item.type || $t('statistics.log.waf.unknownType'),
    percent: total ? Math.round((Number(item.count ?? 0) / total) * 100) : 0,
  }));
});

const empty = computed(() => !Number(summary.data.value?.total ?? 0));
const element = ref<EchartsUIType>();
const { renderEcharts } = useEcharts(element);
watch(
  () => [summary.data.value, tab.value],
  () => {
    if (empty.value || tab.value !== 'overview') return;
    void renderEcharts(
      wafTrendOption(
        summary.data.value?.trend ?? [],
        summary.data.value?.stepSeconds ?? 60,
        zone.value,
        {
          blocked: $t('statistics.log.waf.blocked'),
          observed: $t('statistics.log.waf.observed'),
        },
      ),
    );
  },
  { flush: 'post', immediate: true },
);
</script>
<template>
  <Page>
    <a-card>
      <a-tabs v-model:active-key="tab">
        <a-tab-pane key="overview" :tab="$t('statistics.log.waf.overview')">
          <div class="mb-3 flex flex-wrap items-center gap-3">
            <RangeBar
              v-model:custom="custom"
              v-model:range="range"
              :ranges="logRanges"
            />
            <a-input
              v-model:value="hostInput"
              allow-clear
              class="!w-52"
              :placeholder="$t('statistics.filter.host')"
              @press-enter="search"
            />
            <a-input
              v-if="logsByUser"
              v-model:value="userInput"
              allow-clear
              class="!w-32"
              :placeholder="$t('statistics.filter.userId')"
              @press-enter="search"
            />
            <a-button type="primary" @click="search">
              {{ $t('statistics.filter.search') }}
            </a-button>
          </div>
          <a-alert
            v-if="summary.isError.value"
            type="error"
            :message="$t('statistics.loadError')"
          />
          <template v-else>
            <a-alert
              v-if="summary.data.value && !summary.data.value.available"
              class="mb-3"
              type="warning"
              :message="$t('statistics.logsUnavailable')"
            />
            <div class="grid grid-cols-2 gap-3 lg:grid-cols-5">
              <a-card v-for="tile in tiles" :key="tile.label" size="small">
                <div class="text-muted-foreground text-xs">
                  {{ tile.label }}
                </div>
                <div class="mt-1 text-2xl font-semibold">{{ tile.value }}</div>
              </a-card>
            </div>
            <div class="mt-3 grid gap-3 xl:grid-cols-3">
              <a-card
                class="xl:col-span-2"
                size="small"
                :title="$t('statistics.log.waf.trend')"
              >
                <a-empty
                  v-if="empty"
                  class="!my-0 flex h-64 flex-col items-center justify-center"
                  :description="$t('statistics.noData')"
                />
                <EchartsUI v-show="!empty" ref="element" height="256px" />
              </a-card>
              <a-card size="small" :title="$t('statistics.log.waf.types')">
                <a-empty
                  v-if="types.length === 0"
                  :description="$t('statistics.noData')"
                />
                <div v-for="item in types" :key="item.name" class="mb-2">
                  <div class="flex justify-between text-sm">
                    <span class="break-all">{{ item.name }}</span>
                    <span class="text-muted-foreground">{{ item.count }}</span>
                  </div>
                  <a-progress
                    :percent="item.percent"
                    :show-info="false"
                    size="small"
                  />
                </div>
              </a-card>
            </div>
          </template>
        </a-tab-pane>
        <a-tab-pane key="search" :tab="$t('statistics.log.search')">
          <LogTable kind="WAF" @requested="tab = 'downloads'" />
        </a-tab-pane>
        <a-tab-pane key="downloads" :tab="$t('statistics.log.downloads')">
          <LogDownloads :active="tab === 'downloads'" />
        </a-tab-pane>
      </a-tabs>
    </a-card>
  </Page>
</template>
