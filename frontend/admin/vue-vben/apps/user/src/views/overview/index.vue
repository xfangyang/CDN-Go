<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { useUserOverview } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

import OverviewBalance from './overview-balance.vue';
import OverviewPackages from './overview-packages.vue';

const auth = useUserAuth();
const { data, isPending, isFetching, isError, refetch } = useUserOverview();
</script>
<template>
  <Page auto-content-height :title="$t('overview.title')">
    <a-space direction="vertical" class="w-full" :size="16">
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
      <template v-else>
        <a-card data-testid="portal-success">
          <div class="flex flex-wrap items-center justify-between gap-3">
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
              </div>
            </div>
            <a-button
              data-testid="portal-refresh"
              :loading="isFetching"
              @click="refetch()"
            >
              {{ $t('portal.refresh') }}
            </a-button>
          </div>
          <div class="mt-5 grid grid-cols-1 gap-3 sm:grid-cols-3">
            <RouterLink
              v-if="data.announcements !== undefined"
              to="/announcements"
              class="bg-accent/50 hover:bg-accent rounded-lg px-4 py-3 transition-colors"
              data-testid="overview-announcements"
            >
              <div class="text-muted-foreground text-xs">
                {{ $t('system.announcements') }}
              </div>
              <div class="text-foreground mt-1 text-2xl font-semibold">
                {{ data.announcements }}
              </div>
            </RouterLink>
            <RouterLink
              v-if="data.unreadMessages !== undefined"
              to="/messages"
              class="bg-accent/50 hover:bg-accent rounded-lg px-4 py-3 transition-colors"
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
            <div
              v-if="data.messages !== undefined"
              class="bg-accent/50 rounded-lg px-4 py-3"
            >
              <div class="text-muted-foreground text-xs">
                {{ $t('system.messages') }}
              </div>
              <div class="mt-1 text-2xl font-semibold">{{ data.messages }}</div>
            </div>
          </div>
        </a-card>
        <a-card
          v-if="data.announcements !== undefined"
          :title="$t('system.announcements')"
          data-testid="overview-announcement-preview"
        >
          <a-space v-if="data.recentAnnouncements?.length" direction="vertical">
            <RouterLink
              v-for="item in data.recentAnnouncements"
              :key="item.id"
              to="/announcements"
            >
              {{ item.title }}
            </RouterLink>
          </a-space>
          <a-empty v-else :description="$t('portal.empty')" />
          <RouterLink class="mt-3 block" to="/announcements">
            {{ $t('overview.details') }}
          </RouterLink>
        </a-card>
        <a-row :gutter="[16, 16]">
          <a-col v-if="auth.menuKeys.includes('recharge')" :xs="24" :md="12">
            <OverviewBalance />
          </a-col>
          <a-col v-if="auth.menuKeys.includes('my-packages')" :xs="24" :md="12">
            <OverviewPackages />
          </a-col>
        </a-row>
      </template>
    </a-space>
  </Page>
</template>
