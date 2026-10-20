<script setup lang="ts">
import { Page } from '@vben/common-ui';

import {
  licenseDate,
  licenseModeColor,
  licenseModeName,
  useAdminOverview,
} from '#/api';
import { $t } from '#/locales';

const { data, isPending, isFetching, isError, refetch } = useAdminOverview();
</script>
<template>
  <Page auto-content-height :title="$t('overview.title')">
    <a-space direction="vertical" class="w-full" :size="16">
      <a-spin
        v-if="isPending"
        data-testid="admin-overview-loading"
        :spinning="true"
        :tip="$t('overview.loading')"
      >
        <section class="h-24"></section>
      </a-spin>
      <a-card v-else-if="isError" data-testid="admin-overview-error">
        <a-alert type="error" :message="$t('overview.error')" /><a-button
          data-testid="admin-overview-retry"
          @click="refetch()"
        >
          {{ $t('overview.retry') }}
        </a-button>
      </a-card>
      <a-empty
        v-else-if="!data?.account"
        data-testid="admin-overview-empty"
        :description="$t('overview.empty')"
      />
      <template v-else>
        <a-card data-testid="admin-overview-success">
          <a-space class="w-full justify-between" wrap>
            <a-typography-title :level="3">
              {{
                $t('overview.greeting', {
                  name: data.account.nickname || data.account.username,
                })
              }}
            </a-typography-title>
            <a-button
              data-testid="admin-overview-refresh"
              :loading="isFetching"
              @click="refetch()"
            >
              {{ $t('overview.refresh') }}
            </a-button>
          </a-space>
          <a-descriptions :column="{ xs: 1, md: 2 }">
            <a-descriptions-item :label="$t('overview.version')">
              {{ data.version }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('overview.database')">
              {{
                $t(
                  `overview.${data.databaseStatus === 'AVAILABLE' ? 'available' : 'unavailable'}`,
                )
              }}
            </a-descriptions-item>
          </a-descriptions>
        </a-card>
        <a-row :gutter="[16, 16]">
          <a-col v-if="data.accounts" :xs="24" :md="12">
            <a-card
              :title="$t('overview.accounts')"
              data-testid="overview-accounts"
            >
              <a-statistic
                :title="$t('overview.customers')"
                :value="data.accounts.customers"
              />
              <a-statistic
                v-if="data.accounts.administrators !== undefined"
                :title="$t('overview.administrators')"
                :value="data.accounts.administrators"
              />
              <RouterLink to="/cdn/customers">
                {{ $t('overview.details') }}
              </RouterLink>
            </a-card>
          </a-col>
          <a-col v-if="data.tasks" :xs="24" :md="12">
            <a-card :title="$t('overview.tasks')" data-testid="overview-tasks">
              <a-descriptions :column="1">
                <a-descriptions-item
                  v-for="status in [
                    'pending',
                    'running',
                    'retry',
                    'failed',
                  ] as const"
                  :key="status"
                  :label="$t(`overview.${status}`)"
                >
                  {{ data.tasks[status] }}
                </a-descriptions-item>
              </a-descriptions>
              <RouterLink to="/cdn/tasks">
                {{ $t('overview.details') }}
              </RouterLink>
            </a-card>
          </a-col>
          <a-col v-if="data.license" :xs="24" :md="12">
            <a-card
              :title="$t('overview.license')"
              data-testid="overview-license"
            >
              <a-tag :color="licenseModeColor(data.license.runtime?.mode)">
                {{ licenseModeName(data.license.runtime?.mode) }}
              </a-tag>
              <a-descriptions :column="1">
                <a-descriptions-item :label="$t('overview.expiresAt')">
                  {{
                    licenseDate(data.license.expiresAt, data.license.timeZone)
                  }}
                </a-descriptions-item>
              </a-descriptions>
              <RouterLink to="/cdn/license">
                {{ $t('overview.details') }}
              </RouterLink>
            </a-card>
          </a-col>
          <a-col
            v-for="section in [
              'network',
              'trends',
              'top',
              'services',
              'elasticsearch',
            ]"
            :key="section"
            :xs="24"
            :md="12"
          >
            <a-card :title="$t(`overview.${section}`)">
              <a-empty :description="$t('overview.notConnected')" />
            </a-card>
          </a-col>
        </a-row>
      </template>
    </a-space>
  </Page>
</template>
