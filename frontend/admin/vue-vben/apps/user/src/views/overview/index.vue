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
          <a-space class="w-full justify-between" wrap>
            <a-typography-title :level="3">
              {{
                $t('overview.greeting', {
                  name: data.account.nickname || data.account.username,
                })
              }}
            </a-typography-title>
            <a-button
              data-testid="portal-refresh"
              :loading="isFetching"
              @click="refetch()"
            >
              {{ $t('portal.refresh') }}
            </a-button>
          </a-space>
          <a-descriptions :column="1">
            <a-descriptions-item :label="$t('account.username')">
              {{ data.account.username }}
            </a-descriptions-item>
            <a-descriptions-item
              v-if="data.announcements !== undefined"
              :label="$t('system.announcements')"
            >
              <RouterLink
                to="/announcements"
                data-testid="overview-announcements"
              >
                {{ data.announcements }}
              </RouterLink>
            </a-descriptions-item>
            <a-descriptions-item
              v-if="data.unreadMessages !== undefined"
              :label="$t('overview.unread')"
            >
              <RouterLink to="/messages" data-testid="overview-messages">
                {{ data.unreadMessages }}
              </RouterLink>
            </a-descriptions-item>
            <a-descriptions-item
              v-if="data.messages !== undefined"
              :label="$t('system.messages')"
            >
              {{ data.messages }}
            </a-descriptions-item>
          </a-descriptions>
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
