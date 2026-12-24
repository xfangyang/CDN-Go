<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnBan, CdnBanStats, CdnBanView } from '#/api';

import { ref } from 'vue';

import { Page } from '@vben/common-ui';

import { message } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnBans,
  fetchCdnBanStats,
  unblockCdnBanIp,
  unblockCdnBanSite,
} from '#/api';
import { $t } from '#/locales';
import { fetchOwnerOptions, fetchSiteOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import { formatRuleRef } from './rule-ref';

// M7-07 / §9.12: the block log of every site, with unblocking and statistics.
const error = ref('');
const stats = ref<CdnBanStats>();
const days = ref(7);
const lastFilter = ref<{ ip?: string; siteId?: string; userId?: string }>({});
const stateColor: Record<string, string> = {
  BAN_STATE_ACTIVE: 'red',
  BAN_STATE_EXPIRED: 'default',
  BAN_STATE_LIFTED: 'green',
};

async function loadStats() {
  try {
    stats.value = await fetchCdnBanStats(lastFilter.value, days.value);
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
  }
}

const gridOptions: VxeGridProps<CdnBan> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        lastFilter.value = {
          ip: values.ip,
          siteId: values.siteId,
          userId: values.userId,
        };
        void loadStats();
        try {
          const view: CdnBanView = values.view || 'BAN_VIEW_CURRENT';
          return await fetchCdnBans(
            view,
            lastFilter.value,
            page.currentPage,
            page.pageSize,
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('ban.loadFailed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'ip', title: $t('ban.ip'), minWidth: 160 },
    { field: 'siteDomain', title: $t('ban.site'), minWidth: 180 },
    { field: 'userId', title: $t('ban.userId'), width: 100 },
    {
      field: 'reason',
      title: $t('ban.reason'),
      width: 120,
      formatter: ({ cellValue }) => $t(`ban.enum.${cellValue}`),
    },
    {
      field: 'ruleRef',
      title: $t('ban.rule'),
      minWidth: 160,
      formatter: ({ cellValue }) => formatRuleRef(cellValue, $t),
    },
    {
      field: 'nodeIds',
      title: $t('ban.nodes'),
      width: 90,
      formatter: ({ cellValue }) => String((cellValue ?? []).length),
    },
    {
      field: 'bannedAt',
      title: $t('ban.bannedAt'),
      formatter: 'formatDateTime',
      width: 170,
    },
    {
      field: 'expiresAt',
      title: $t('ban.expiresAt'),
      formatter: 'formatDateTime',
      width: 170,
    },
    {
      field: 'state',
      title: $t('ban.state'),
      width: 110,
      slots: { default: 'state' },
    },
    {
      field: 'actions',
      title: $t('ban.actions'),
      width: 190,
      slots: { default: 'actions' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        fieldName: 'view',
        component: 'Select',
        label: $t('ban.state'),
        defaultValue: 'BAN_VIEW_CURRENT',
        componentProps: {
          options: [
            { label: $t('ban.tabCurrent'), value: 'BAN_VIEW_CURRENT' },
            { label: $t('ban.tabHistory'), value: 'BAN_VIEW_HISTORY' },
          ],
        },
      },
      {
        fieldName: 'userId',
        componentProps: { load: fetchOwnerOptions },
        component: 'CdnEntitySelect',
        label: $t('ban.userId'),
      },
      {
        fieldName: 'siteId',
        componentProps: { load: fetchSiteOptions },
        component: 'CdnEntitySelect',
        label: $t('ban.siteId'),
      },
      { fieldName: 'ip', component: 'Input', label: $t('ban.ip') },
    ],
  },
});

async function lift(run: () => ReturnType<typeof unblockCdnBanIp>) {
  try {
    const task = await run();
    message.success(
      $t('ban.unblocked', {
        count: task.ips?.length ?? 0,
        n: task.nodeTotal ?? 0,
      }),
    );
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    message.error($t('ban.unblockFailed'));
  } finally {
    void grid.reload();
  }
}
const unblockIp = (row: CdnBan) =>
  lift(() => unblockCdnBanIp(String(row.siteId), String(row.ip)));
const unblockSite = (row: CdnBan) =>
  lift(() => unblockCdnBanSite(String(row.siteId)));
</script>
<template>
  <Page auto-content-height>
    <a-card size="small" class="mb-2" data-testid="cdn-ban-stats">
      <div class="flex flex-wrap items-center gap-6">
        <a-statistic
          :title="$t('ban.statsCurrent')"
          :value="Number(stats?.current ?? 0)"
        />
        <a-statistic
          :title="$t('ban.statsTotal')"
          :value="Number(stats?.total ?? 0)"
        />
        <a-statistic
          :title="$t('ban.statsIps')"
          :value="Number(stats?.distinctIps ?? 0)"
        />
        <div class="flex flex-wrap gap-2">
          <a-tag v-for="item in stats?.reasons ?? []" :key="item.reason">
            {{ $t(`ban.enum.${item.reason}`) }} · {{ item.count }}
          </a-tag>
        </div>
        <a-select
          v-model:value="days"
          class="w-32"
          :options="
            [7, 14, 30].map((n) => ({
              label: $t('ban.range', { n }),
              value: n,
            }))
          "
          @change="loadStats"
        />
      </div>
    </a-card>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="cdn-ban-error"
    />
    <Grid :table-title="$t('ban.title')" data-testid="cdn-ban-grid">
      <template #state="{ row }">
        <a-tag :color="stateColor[row.state ?? '']">
          {{ $t(`ban.enum.${row.state}`) }}
        </a-tag>
      </template>
      <template #actions="{ row }">
        <template v-if="row.state === 'BAN_STATE_ACTIVE'">
          <a-popconfirm
            :title="$t('ban.confirmIp', { ip: row.ip })"
            @confirm="unblockIp(row)"
          >
            <a-button
              v-access:code="['cdn:ban:manage']"
              size="small"
              danger
              data-testid="cdn-ban-unblock"
            >
              {{ $t('ban.unblockIp') }}
            </a-button>
          </a-popconfirm>
          <a-popconfirm
            :title="$t('ban.confirmSite')"
            @confirm="unblockSite(row)"
          >
            <a-button
              v-access:code="['cdn:ban:manage']"
              class="ml-1"
              size="small"
              danger
              data-testid="cdn-ban-unblock-site"
            >
              {{ $t('ban.unblockSite') }}
            </a-button>
          </a-popconfirm>
        </template>
      </template>
    </Grid>
  </Page>
</template>
