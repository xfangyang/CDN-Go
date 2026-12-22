<script setup lang="ts">
import { computed } from 'vue';

import { Page } from '@vben/common-ui';

import {
  dateTimeText,
  useRefreshUserFigures,
  useUserOverview,
  useUserSummary,
} from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

import NetworkCard from './network-card.vue';
import OverviewBalance from './overview-balance.vue';
import OverviewPackages from './overview-packages.vue';
import TopCard from './top-card.vue';
import TrendCard from './trend-card.vue';

const auth = useUserAuth();
const { data, isPending, isFetching, isError, refetch } = useUserOverview();
const summary = useUserSummary();
const refreshFigures = useRefreshUserFigures();
const lastLogin = computed(() => summary.data.value?.lastLogin);
const usage = computed(() => {
  const value = summary.data.value?.usage;
  return [
    { key: 'domains', value: value?.domains },
    { key: 'streams', value: value?.streams },
    { key: 'certificates', value: value?.certificates },
    { key: 'purchased', value: value?.packages },
  ].filter((item) => item.value !== undefined);
});

function refreshAll() {
  void refetch();
  void summary.refetch();
  void refreshFigures();
}
</script>
<template>
  <Page auto-content-height>
    <a-spin
      v-if="isPending"
      data-testid="portal-loading"
      :spinning="true"
      :tip="$t('portal.loading')"
    >
      <section class="h-24"></section>
    </a-spin>
    <a-card v-else-if="isError" data-testid="portal-error">
      <a-alert type="error" :message="$t('portal.error')" />
      <a-button data-testid="portal-retry" @click="refetch()">
        {{ $t('portal.retry') }}
      </a-button>
    </a-card>
    <a-empty
      v-else-if="!data?.account"
      data-testid="portal-empty"
      :description="$t('portal.empty')"
    />
    <div
      v-else
      class="grid grid-cols-1 items-start gap-4 xl:grid-cols-[minmax(0,1fr)_320px]"
    >
      <div class="min-w-0 space-y-4">
        <a-card data-testid="portal-success">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <a-typography-title :level="3" class="!mb-1">
                {{
                  $t('overview.greeting', {
                    name: data.account.nickname || data.account.username,
                  })
                }}
              </a-typography-title>
              <div class="text-muted-foreground text-sm">
                {{ $t('account.username') }}：{{ data.account.username }}
                <span class="ml-3">
                  {{ $t('overview.accountId') }}：{{ data.account.id }}
                </span>
              </div>
            </div>
            <a-button
              data-testid="portal-refresh"
              :loading="isFetching"
              @click="refreshAll"
            >
              {{ $t('portal.refresh') }}
            </a-button>
          </div>
          <div
            class="bg-accent/40 mt-4 grid grid-cols-1 gap-4 rounded-lg p-4 sm:grid-cols-2 lg:grid-cols-4"
          >
            <OverviewBalance v-if="auth.menuKeys.includes('recharge')" />
            <div>
              <div class="text-muted-foreground text-xs">
                {{ $t('overview.lastLogin') }}
              </div>
              <div class="mt-1 text-sm">
                {{
                  dateTimeText(lastLogin?.time, summary.data.value?.timeZone) ||
                  '—'
                }}
              </div>
            </div>
            <div>
              <div class="text-muted-foreground text-xs">
                {{ $t('overview.loginIp') }}
              </div>
              <div class="mt-1 break-all text-sm">
                {{ lastLogin?.ip || '—' }}
                <span v-if="lastLogin?.location" class="text-muted-foreground">
                  （{{ lastLogin.location }}）
                </span>
              </div>
            </div>
            <div class="flex gap-6">
              <RouterLink
                v-if="data.unreadMessages !== undefined"
                to="/messages"
                data-testid="overview-messages"
              >
                <div class="text-muted-foreground text-xs">
                  {{ $t('overview.unread') }}
                </div>
                <div
                  class="mt-1 text-2xl font-semibold"
                  :class="
                    data.unreadMessages ? 'text-primary' : 'text-foreground'
                  "
                >
                  {{ data.unreadMessages }}
                </div>
              </RouterLink>
              <RouterLink
                v-if="data.announcements !== undefined"
                to="/announcements"
                data-testid="overview-announcements"
              >
                <div class="text-muted-foreground text-xs">
                  {{ $t('system.announcements') }}
                </div>
                <div class="text-foreground mt-1 text-2xl font-semibold">
                  {{ data.announcements }}
                </div>
              </RouterLink>
            </div>
          </div>
        </a-card>

        <NetworkCard :time-zone="data.timeZone" />
        <div class="grid grid-cols-1 gap-4 2xl:grid-cols-2">
          <TrendCard :time-zone="data.timeZone" />
          <TopCard />
        </div>
      </div>

      <div class="min-w-0 space-y-4">
        <a-card
          v-if="data.announcements !== undefined"
          :title="$t('system.announcements')"
          data-testid="overview-announcement-preview"
        >
          <template #extra>
            <RouterLink to="/announcements" class="text-primary text-sm">
              {{ $t('overview.details') }}
            </RouterLink>
          </template>
          <div v-if="data.recentAnnouncements?.length" class="space-y-2">
            <RouterLink
              v-for="item in data.recentAnnouncements"
              :key="item.id"
              to="/announcements"
              class="block text-sm"
            >
              {{ item.title }}
            </RouterLink>
          </div>
          <a-empty v-else :description="$t('portal.empty')" />
        </a-card>

        <OverviewPackages v-if="auth.menuKeys.includes('my-packages')" />

        <a-card
          v-if="usage.length > 0"
          :title="$t('overview.usage')"
          data-testid="overview-usage"
        >
          <div
            v-for="item in usage"
            :key="item.key"
            class="flex items-center justify-between py-1 text-sm"
          >
            <span class="text-muted-foreground">
              {{ $t(`overview.usageItem.${item.key}`) }}
            </span>
            <span class="text-base font-semibold">{{ item.value }}</span>
          </div>
        </a-card>
      </div>
    </div>
  </Page>
</template>
