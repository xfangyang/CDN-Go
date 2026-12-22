<script setup lang="ts">
import type { MyBan, MyBanView } from '#/api';

import { computed, ref, watch } from 'vue';

import { Page } from '@vben/common-ui';

import { message } from 'ant-design-vue';

import {
  myBanApi,
  useMyBans,
  useMyBanStats,
  useMySites,
  useUserDates,
} from '#/api';
import { $t } from '#/locales';

import PackageListState from '../packages/package-list-state.vue';
import PackagePages from '../packages/package-pages.vue';
import { blacklistCsv } from './export';
import { formatRuleRef } from './rule-ref';

// M7-07 / §9.12: the block log of the customer's own sites.
type Tab = 'current' | 'history' | 'stats';
const dates = useUserDates();
const tab = ref<Tab>('current');
const siteId = ref('');
const ipInput = ref('');
const filter = ref({ ip: '', siteId: '' });
const page = ref(1);
const pageSize = 20;
const view = computed<MyBanView>(() =>
  tab.value === 'history' ? 'BAN_VIEW_HISTORY' : 'BAN_VIEW_CURRENT',
);
const bans = useMyBans(view, filter, page, pageSize);
const sitePage = ref(1);
const sites = useMySites(sitePage, 100);
const siteOptions = computed(() => [
  { label: $t('ban.allSites'), value: '' },
  ...(sites.data.value?.items ?? []).map((site) => ({
    label: site.domains?.[0] ?? String(site.id),
    value: String(site.id),
  })),
]);
const days = ref(7);
const stats = useMyBanStats(days, siteId);
const busy = ref('');
const maxDay = computed(() =>
  Math.max(1, ...(stats.data.value?.days ?? []).map((d) => Number(d.count))),
);
const stateColor: Record<string, string> = {
  BAN_STATE_ACTIVE: 'red',
  BAN_STATE_EXPIRED: 'default',
  BAN_STATE_LIFTED: 'green',
};

const columns = computed(() => {
  const base = [
    { dataIndex: 'ip', title: $t('ban.ip') },
    { dataIndex: 'siteDomain', title: $t('ban.site') },
    { dataIndex: 'reason', title: $t('ban.reason') },
    { dataIndex: 'ruleRef', title: $t('ban.rule') },
    { dataIndex: 'bannedAt', title: $t('ban.bannedAt') },
    { dataIndex: 'expiresAt', title: $t('ban.expiresAt') },
  ];
  return tab.value === 'current'
    ? [...base, { dataIndex: 'actions', title: $t('ban.actions') }]
    : [
        ...base,
        { dataIndex: 'unbannedAt', title: $t('ban.unbannedAt') },
        { dataIndex: 'state', title: $t('ban.state') },
      ];
});

watch([tab, siteId], () => {
  page.value = 1;
  filter.value = { ...filter.value, siteId: siteId.value };
});

function search() {
  page.value = 1;
  filter.value = { ip: ipInput.value, siteId: siteId.value };
}

async function lift(run: () => ReturnType<typeof myBanApi.unblockIp>) {
  busy.value = 'lifting';
  try {
    const task = await run();
    message.success(
      $t('ban.unblocked', {
        count: task.ips?.length ?? 0,
        n: task.nodeTotal ?? 0,
      }),
    );
  } catch (error) {
    message.error(
      error instanceof Error ? error.message : $t('ban.unblockFailed'),
    );
  } finally {
    busy.value = '';
    await Promise.all([bans.refetch(), stats.refetch()]);
  }
}

function unblockIp(row: MyBan) {
  return lift(() => myBanApi.unblockIp(String(row.siteId), String(row.ip)));
}

function unblockSite() {
  return lift(() => myBanApi.unblockSite(siteId.value));
}

async function exportList() {
  busy.value = 'exporting';
  try {
    const items = await myBanApi.exportCurrent(filter.value);
    if (items.length === 0) {
      message.info($t('ban.exportEmpty'));
      return;
    }
    const url = URL.createObjectURL(
      new Blob([blacklistCsv(items)], { type: 'text/csv;charset=utf-8' }),
    );
    const link = document.createElement('a');
    link.href = url;
    link.download = 'blacklist.csv';
    link.click();
    URL.revokeObjectURL(url);
  } catch {
    message.error($t('ban.loadFailed'));
  } finally {
    busy.value = '';
  }
}
</script>

<template>
  <Page auto-content-height :title="$t('ban.title')">
    <a-card data-testid="user-bans">
      <a-tabs v-model:active-key="tab">
        <a-tab-pane key="current" :tab="$t('ban.tabCurrent')" />
        <a-tab-pane key="history" :tab="$t('ban.tabHistory')" />
        <a-tab-pane key="stats" :tab="$t('ban.tabStats')" />
      </a-tabs>
      <div class="mb-4 flex flex-wrap items-center gap-2">
        <a-select
          v-model:value="siteId"
          class="min-w-48"
          :options="siteOptions"
          data-testid="user-ban-site"
        />
        <template v-if="tab !== 'stats'">
          <a-input
            v-model:value="ipInput"
            class="w-48"
            allow-clear
            :placeholder="$t('ban.searchIp')"
            data-testid="user-ban-ip"
            @press-enter="search"
          />
          <a-button data-testid="user-ban-search" @click="search">
            {{ $t('ban.search') }}
          </a-button>
          <a-button :loading="bans.isFetching.value" @click="bans.refetch()">
            {{ $t('ban.refresh') }}
          </a-button>
        </template>
        <template v-if="tab === 'current'">
          <a-button
            :loading="busy === 'exporting'"
            data-testid="user-ban-export"
            @click="exportList"
          >
            {{ $t('ban.exportList') }}
          </a-button>
          <a-popconfirm
            v-if="siteId"
            :title="$t('ban.confirmSite')"
            @confirm="unblockSite"
          >
            <a-button
              danger
              :loading="busy === 'lifting'"
              data-testid="user-ban-unblock-site"
            >
              {{ $t('ban.unblockSite') }}
            </a-button>
          </a-popconfirm>
        </template>
        <a-select
          v-if="tab === 'stats'"
          v-model:value="days"
          class="w-32"
          :options="
            [7, 14, 30].map((n) => ({
              label: $t('ban.range', { n }),
              value: n,
            }))
          "
        />
      </div>

      <template v-if="tab === 'stats'">
        <a-row :gutter="16" data-testid="user-ban-stats">
          <a-col :span="8">
            <a-statistic
              :title="$t('ban.statsCurrent')"
              :value="Number(stats.data.value?.current ?? 0)"
            />
          </a-col>
          <a-col :span="8">
            <a-statistic
              :title="$t('ban.statsTotal')"
              :value="Number(stats.data.value?.total ?? 0)"
            />
          </a-col>
          <a-col :span="8">
            <a-statistic
              :title="$t('ban.statsIps')"
              :value="Number(stats.data.value?.distinctIps ?? 0)"
            />
          </a-col>
        </a-row>
        <a-empty
          v-if="stats.data.value && Number(stats.data.value.total) === 0"
          class="mt-6"
          :description="$t('ban.noStats')"
        />
        <template v-else-if="stats.data.value">
          <h4 class="mb-2 mt-6">{{ $t('ban.statsReasons') }}</h4>
          <div class="flex flex-wrap gap-2">
            <a-tag
              v-for="item in stats.data.value.reasons ?? []"
              :key="item.reason"
            >
              {{ $t(`ban.enum.${item.reason}`) }} · {{ item.count }}
            </a-tag>
          </div>
          <h4 class="mb-2 mt-6">{{ $t('ban.statsDays') }}</h4>
          <div class="flex flex-col gap-1" data-testid="user-ban-days">
            <div
              v-for="item in stats.data.value.days ?? []"
              :key="item.date"
              class="flex items-center gap-2"
            >
              <span class="w-24 shrink-0 text-gray-500">{{ item.date }}</span>
              <div
                class="h-3 rounded bg-blue-500"
                :style="{
                  width: `${(Number(item.count) / maxDay) * 100}%`,
                  minWidth: '2px',
                }"
              ></div>
              <span>{{ item.count }}</span>
            </div>
          </div>
        </template>
      </template>

      <template v-else>
        <PackageListState
          :empty="!bans.data.value?.items.length"
          :empty-text="
            tab === 'current' ? $t('ban.emptyCurrent') : $t('ban.emptyHistory')
          "
          :failed="bans.isError.value"
          :loading="bans.isPending.value"
          test-id="user-bans-list"
          @retry="bans.refetch()"
        >
          <a-table
            row-key="id"
            :columns="columns"
            :data-source="bans.data.value?.items ?? []"
            :pagination="false"
            :scroll="{ x: 900 }"
          >
            <template #bodyCell="{ column, record }">
              <template v-if="column.dataIndex === 'reason'">
                {{ $t(`ban.enum.${record.reason}`) }}
              </template>
              <template
                v-else-if="
                  ['bannedAt', 'expiresAt', 'unbannedAt'].includes(
                    String(column.dataIndex),
                  )
                "
              >
                {{
                  record[String(column.dataIndex)]
                    ? dates.format(record[String(column.dataIndex)])
                    : ''
                }}
              </template>
              <template v-else-if="column.dataIndex === 'ruleRef'">
                {{ formatRuleRef(record.ruleRef, $t) }}
              </template>
              <a-tag
                v-else-if="column.dataIndex === 'state'"
                :color="stateColor[record.state ?? '']"
              >
                {{ $t(`ban.enum.${record.state}`) }}
              </a-tag>
              <a-popconfirm
                v-else-if="column.dataIndex === 'actions'"
                :title="$t('ban.confirmIp', { ip: record.ip })"
                @confirm="unblockIp(record)"
              >
                <a-button
                  size="small"
                  danger
                  :loading="busy === 'lifting'"
                  data-testid="user-ban-unblock"
                >
                  {{ $t('ban.unblockIp') }}
                </a-button>
              </a-popconfirm>
            </template>
          </a-table>
        </PackageListState>
        <PackagePages
          :page="page"
          :page-size="pageSize"
          :total="bans.data.value?.total ?? 0"
          @change="page = $event"
        />
      </template>
    </a-card>
  </Page>
</template>
