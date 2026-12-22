<script setup lang="ts">
import type { CdnTone } from '@vben/icons/cdn';

import { computed } from 'vue';

import { Page } from '@vben/common-ui';
import {
  AccountHero,
  CardTitle,
  cdnTones,
  IconChip,
  MetricTile,
} from '@vben/icons/cdn';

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
    {
      icon: 'globe' as const,
      key: 'domains',
      tone: 'cyan' as const,
      value: value?.domains,
    },
    {
      icon: 'port' as const,
      key: 'streams',
      tone: 'violet' as const,
      value: value?.streams,
    },
    {
      icon: 'certificate' as const,
      key: 'certificates',
      tone: 'green' as const,
      value: value?.certificates,
    },
    {
      icon: 'cart' as const,
      key: 'purchased',
      tone: 'orange' as const,
      value: value?.packages,
    },
  ].filter((item) => item.value !== undefined);
});

// 使用统计小方块的淡色底。
const tint = (tone: CdnTone) => ({
  background: `color-mix(in srgb, ${cdnTones[tone]} 7%, transparent)`,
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
        <AccountHero
          :name="data.account.nickname || data.account.username"
          data-testid="portal-success"
        >
          <div class="text-xl font-semibold">
            {{
              $t('overview.greeting', {
                name: data.account.nickname || data.account.username,
              })
            }}
          </div>
          <div class="text-xs opacity-80">
            {{ $t('account.username') }}：{{ data.account.username }}
            <span class="ml-3">
              {{ $t('overview.accountId') }}：{{ data.account.id }}
            </span>
          </div>
          <template #action>
            <a-button
              class="!border-0 !bg-white !text-[#1668dc]"
              data-testid="portal-refresh"
              :loading="isFetching"
              @click="refreshAll"
            >
              {{ $t('portal.refresh') }}
            </a-button>
          </template>
        </AccountHero>

        <div class="grid grid-cols-[repeat(auto-fit,minmax(190px,1fr))] gap-4">
          <MetricTile
            v-if="auth.menuKeys.includes('recharge')"
            icon="wallet"
            tone="blue"
          >
            <OverviewBalance />
          </MetricTile>
          <MetricTile icon="clock" tone="cyan">
            <div
              class="text-muted-foreground flex items-center gap-2.5 text-sm"
            >
              <IconChip name="clock" tone="cyan" size="lg" solid />
              {{ $t('overview.lastLogin') }}
            </div>
            <div class="mt-2 text-base font-semibold tabular-nums">
              {{
                dateTimeText(lastLogin?.time, summary.data.value?.timeZone) ||
                '—'
              }}
            </div>
            <div class="text-muted-foreground mt-1 break-all text-xs">
              {{ $t('overview.loginIp') }}：{{ lastLogin?.ip || '—' }}
              <span v-if="lastLogin?.location">
                （{{ lastLogin.location }}）
              </span>
            </div>
          </MetricTile>
          <MetricTile
            v-if="data.unreadMessages !== undefined"
            icon="mail"
            tone="violet"
          >
            <RouterLink
              to="/messages"
              class="block"
              data-testid="overview-messages"
            >
              <div
                class="text-muted-foreground flex items-center gap-2.5 text-sm"
              >
                <IconChip name="mail" tone="violet" size="lg" solid />
                {{ $t('overview.unread') }}
              </div>
              <div
                class="mt-2 text-2xl font-semibold"
                :class="
                  data.unreadMessages ? 'text-primary' : 'text-foreground'
                "
              >
                {{ data.unreadMessages }}
              </div>
              <div class="text-primary mt-1 text-xs">
                {{ $t('overview.details') }}
              </div>
            </RouterLink>
          </MetricTile>
          <MetricTile
            v-if="data.announcements !== undefined"
            icon="megaphone"
            tone="orange"
          >
            <RouterLink
              to="/announcements"
              class="block"
              data-testid="overview-announcements"
            >
              <div
                class="text-muted-foreground flex items-center gap-2.5 text-sm"
              >
                <IconChip name="megaphone" tone="orange" size="lg" solid />
                {{ $t('system.announcements') }}
              </div>
              <div class="text-foreground mt-2 text-2xl font-semibold">
                {{ data.announcements }}
              </div>
              <div class="text-primary mt-1 text-xs">
                {{ $t('overview.details') }}
              </div>
            </RouterLink>
          </MetricTile>
        </div>

        <NetworkCard :time-zone="data.timeZone" />
        <div class="grid grid-cols-1 gap-4 2xl:grid-cols-2">
          <TrendCard :time-zone="data.timeZone" />
          <TopCard />
        </div>
      </div>

      <div class="min-w-0 space-y-4">
        <a-card
          v-if="data.announcements !== undefined"
          data-testid="overview-announcement-preview"
        >
          <template #title>
            <CardTitle icon="megaphone" tone="orange">
              {{ $t('system.announcements') }}
            </CardTitle>
          </template>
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
              class="flex items-center gap-2.5 text-sm"
            >
              <IconChip name="megaphone" tone="orange" size="sm" />
              {{ item.title }}
            </RouterLink>
          </div>
          <a-empty v-else :description="$t('portal.empty')" />
        </a-card>

        <OverviewPackages v-if="auth.menuKeys.includes('my-packages')" />

        <a-card v-if="usage.length > 0" data-testid="overview-usage">
          <template #title>
            <CardTitle icon="pie" tone="cyan">
              {{ $t('overview.usage') }}
            </CardTitle>
          </template>
          <div class="grid grid-cols-2 gap-2.5">
            <div
              v-for="item in usage"
              :key="item.key"
              class="flex items-center gap-2.5 rounded-lg px-3 py-2.5"
              :style="tint(item.tone)"
            >
              <IconChip :name="item.icon" :tone="item.tone" />
              <span>
                <span class="block text-lg font-semibold tabular-nums">
                  {{ item.value }}
                </span>
                <span class="text-muted-foreground text-xs">
                  {{ $t(`overview.usageItem.${item.key}`) }}
                </span>
              </span>
            </div>
          </div>
        </a-card>
      </div>
    </div>
  </Page>
</template>
