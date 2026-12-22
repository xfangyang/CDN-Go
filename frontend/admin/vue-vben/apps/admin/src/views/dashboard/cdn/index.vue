<script setup lang="ts">
import { computed } from 'vue';

import { useAccess } from '@vben/access';
import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  dateTimeText,
  licenseModeColor,
  licenseModeName,
  useAdminOverview,
  useCheckMasterLicense,
  useOverviewCertificates,
  useOverviewNodes,
  useOverviewSummary,
  useRefreshOverviewFigures,
} from '#/api';
import { $t } from '#/locales';

import NetworkCard from './network-card.vue';
import OperationsCard from './operations-card.vue';
import TopCard from './top-card.vue';
import TrendCard from './trend-card.vue';

const { data, isPending, isFetching, isError, refetch } = useAdminOverview();
const summary = useOverviewSummary();
const nodes = useOverviewNodes();
const certs = useOverviewCertificates();
const licenseCheck = useCheckMasterLicense();
const refreshFigures = useRefreshOverviewFigures();
// 没有权限的内容不请求、不显示。
const { hasAccessByCodes } = useAccess();
const canRank = computed(() => hasAccessByCodes(['cdn:site:view']));
const canRefreshLicense = computed(() =>
  hasAccessByCodes(['cdn:license:manage']),
);

const zone = computed(() => summary.data.value?.timeZone || 'Asia/Shanghai');
const dash = '—';
const dbOk = computed(() => data.value?.databaseStatus === 'AVAILABLE');
const licenseOk = computed(() => {
  const mode = data.value?.license?.runtime?.mode;
  return !mode || mode === 'LICENSE_RUN_MODE_FULL';
});
const taskCounts = computed(() => {
  const raw = data.value?.tasks;
  if (!raw) return undefined;
  const num = (v: unknown) => Number(v ?? 0) || 0;
  // 只提醒最近 24 小时内失败的任务；历史失败在后台任务页查看。
  return { failed: num(raw.failedRecent), retry: num(raw.retry) };
});

// 需要关注：只列真实存在的问题，并给出跳转。
const attention = computed(() => {
  const list: { level: 'error' | 'warning'; text: string; to: string }[] = [];
  const n = nodes.data.value;
  const c = certs.data.value;
  const t = taskCounts.value;
  if (n && n.offline > 0)
    list.push({
      level: 'error',
      text: $t('overview.attOffline', { n: n.offline }),
      to: '/cdn/nodes',
    });
  if (t && t.failed > 0)
    list.push({
      level: 'error',
      text: $t('overview.attFailedTasks', { n: t.failed }),
      to: '/cdn/tasks',
    });
  if (t && t.retry > 0)
    list.push({
      level: 'warning',
      text: $t('overview.attRetryTasks', { n: t.retry }),
      to: '/cdn/tasks',
    });
  if (c && c.failed > 0)
    list.push({
      level: 'error',
      text: $t('overview.attCertFailed', { n: c.failed }),
      to: '/cdn/certificates',
    });
  if (c && c.expiring > 0)
    list.push({
      level: 'warning',
      text: $t('overview.attCertExpiring', { n: c.expiring }),
      to: '/cdn/certificates',
    });
  if (!licenseOk.value)
    list.push({
      level: 'warning',
      text: $t('overview.attLicense'),
      to: '/cdn/license',
    });
  if (data.value && !dbOk.value)
    list.push({
      level: 'error',
      text: $t('overview.attDb'),
      to: '/analytics',
    });
  return list;
});

const taskColor = computed(() => {
  if (taskCounts.value?.failed) return 'red';
  return taskCounts.value?.retry ? 'orange' : 'green';
});

const lastLogin = computed(() => summary.data.value?.lastLogin);
const logsState = computed(() => summary.data.value?.system?.logs);
const stateColor = (state?: string) =>
  ({ AVAILABLE: 'green', DEGRADED: 'orange', UNAVAILABLE: 'red' })[
    state ?? ''
  ] ?? 'default';
const nodeColor = computed(() => {
  const n = nodes.data.value;
  if (!n || n.enabled === 0) return 'default';
  return n.offline > 0 ? 'red' : 'green';
});

const usage = computed(() => {
  const value = summary.data.value?.usage;
  return [
    { key: 'domains', to: '/cdn/sites', value: value?.domains },
    { key: 'streams', to: '/cdn/streams', value: value?.streams },
    {
      key: 'certificates',
      to: '/cdn/certificates',
      value: value?.certificates,
    },
    { key: 'sold', to: '/cdn/user-packages', value: value?.packages },
  ].filter((item) => item.value !== undefined);
});

function refreshAll() {
  void refetch();
  void summary.refetch();
  void nodes.refetch();
  void certs.refetch();
  void refreshFigures();
}

async function refreshLicense() {
  try {
    await licenseCheck.mutateAsync();
    notification.success({ message: $t('overview.licenseRefreshed') });
    void refetch();
  } catch (error) {
    console.error(error);
    notification.error({ message: $t('overview.licenseRefreshFailed') });
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-spin
      v-if="isPending"
      data-testid="admin-overview-loading"
      :spinning="true"
      :tip="$t('overview.loading')"
    >
      <section class="h-24"></section>
    </a-spin>
    <a-card v-else-if="isError" data-testid="admin-overview-error">
      <a-alert type="error" :message="$t('overview.error')" />
      <a-button
        class="mt-3"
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
    <div
      v-else
      class="grid grid-cols-1 items-start gap-4 xl:grid-cols-[minmax(0,1fr)_320px]"
      data-testid="admin-overview-success"
    >
      <div class="min-w-0 space-y-4">
        <OperationsCard />
        <NetworkCard :time-zone="zone" />
        <div class="grid grid-cols-1 gap-4 2xl:grid-cols-2">
          <TrendCard :time-zone="zone" />
          <TopCard v-if="canRank" />
        </div>
      </div>

      <div class="min-w-0 space-y-4">
        <a-card data-testid="overview-account">
          <a-typography-title :level="4" class="!mb-1">
            {{
              $t('overview.greeting', {
                name: data.account.nickname || data.account.username,
              })
            }}
          </a-typography-title>
          <div class="text-muted-foreground text-xs">
            {{ $t('overview.accountId') }}：{{ data.account.id }}
          </div>
          <dl class="bg-accent/40 mb-3 mt-3 space-y-1 rounded-lg p-3 text-sm">
            <div class="flex justify-between gap-3">
              <dt class="text-muted-foreground shrink-0">
                {{ $t('overview.lastLogin') }}
              </dt>
              <dd class="m-0 text-right">
                {{ dateTimeText(lastLogin?.time, zone) || dash }}
              </dd>
            </div>
            <div class="flex justify-between gap-3">
              <dt class="text-muted-foreground shrink-0">
                {{ $t('overview.loginIp') }}
              </dt>
              <dd class="m-0 break-all text-right">
                {{ lastLogin?.ip || dash }}
                <template v-if="lastLogin?.location">
                  （{{ lastLogin.location }}）
                </template>
              </dd>
            </div>
          </dl>
          <a-button
            block
            data-testid="admin-overview-refresh"
            :loading="isFetching"
            @click="refreshAll"
          >
            {{ $t('overview.refresh') }}
          </a-button>
        </a-card>

        <a-card
          v-if="attention.length > 0"
          :title="$t('overview.attention')"
          data-testid="overview-attention"
        >
          <ul class="m-0 list-none space-y-2 p-0">
            <li
              v-for="item in attention"
              :key="item.text"
              class="flex items-center justify-between gap-2 text-sm"
            >
              <span class="flex items-center gap-2">
                <span
                  class="inline-block size-2 shrink-0 rounded-full"
                  :class="
                    item.level === 'error' ? 'bg-red-500' : 'bg-amber-500'
                  "
                ></span>
                {{ item.text }}
              </span>
              <RouterLink :to="item.to" class="text-primary shrink-0">
                {{ $t('overview.details') }}
              </RouterLink>
            </li>
          </ul>
        </a-card>

        <a-card :title="$t('overview.system')" data-testid="overview-system">
          <template #extra>
            <a-button
              size="small"
              :loading="summary.isFetching.value"
              @click="refreshAll"
            >
              {{ $t('overview.checkNow') }}
            </a-button>
          </template>
          <div class="space-y-2 text-sm">
            <div class="flex items-center justify-between">
              <span class="text-muted-foreground">
                {{ $t('overview.master') }}
              </span>
              <a-tag class="!mr-0" :color="dbOk ? 'green' : 'red'">
                {{ $t(`overview.state.${dbOk ? 'AVAILABLE' : 'UNAVAILABLE'}`) }}
              </a-tag>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-muted-foreground">Elasticsearch</span>
              <a-tag class="!mr-0" :color="stateColor(logsState)">
                {{ logsState ? $t(`overview.state.${logsState}`) : dash }}
              </a-tag>
            </div>
            <div
              v-if="data.tasks"
              class="flex items-center justify-between"
              data-testid="overview-tasks"
            >
              <span class="text-muted-foreground">
                {{ $t('overview.tasks') }}
              </span>
              <RouterLink to="/cdn/tasks">
                <a-tag class="!mr-0" :color="taskColor">
                  {{
                    $t('overview.taskState', {
                      failed: taskCounts?.failed ?? 0,
                      retry: taskCounts?.retry ?? 0,
                    })
                  }}
                </a-tag>
              </RouterLink>
            </div>
            <div class="flex items-center justify-between">
              <span class="text-muted-foreground">
                {{ $t('overview.agents') }}
              </span>
              <a-tag class="!mr-0" :color="nodeColor">
                {{
                  nodes.data.value
                    ? $t('overview.agentsOnline', {
                        online: nodes.data.value.online,
                        enabled: nodes.data.value.enabled,
                      })
                    : dash
                }}
              </a-tag>
            </div>
          </div>
          <div class="text-muted-foreground mt-3 text-xs">
            {{ $t('overview.version') }} {{ data.version }}
            <template v-if="summary.data.value?.system?.checkedAt">
              ·
              {{
                $t('overview.checkedAt', {
                  time: dateTimeText(summary.data.value.system.checkedAt, zone),
                })
              }}
            </template>
          </div>
        </a-card>

        <a-card
          v-if="data.license"
          :title="$t('overview.license')"
          data-testid="overview-license"
        >
          <template #extra>
            <a-button
              v-if="canRefreshLicense"
              size="small"
              type="primary"
              :loading="licenseCheck.isPending.value"
              @click="refreshLicense"
            >
              {{ $t('overview.refreshLicense') }}
            </a-button>
          </template>
          <div class="space-y-2 text-sm">
            <div class="flex items-center justify-between">
              <span class="text-muted-foreground">
                {{ $t('overview.licenseState') }}
              </span>
              <a-tag
                class="!mr-0"
                :color="licenseModeColor(data.license.runtime?.mode)"
              >
                {{
                  $t(
                    `license.modes.${licenseModeName(data.license.runtime?.mode)}`,
                  )
                }}
              </a-tag>
            </div>
            <div class="flex justify-between">
              <span class="text-muted-foreground">
                {{ $t('overview.nodeLimit') }}
              </span>
              <span>{{ data.license.nodeLimit ?? dash }}</span>
            </div>
            <div class="flex justify-between">
              <span class="text-muted-foreground">
                {{ $t('overview.nodeCount') }}
              </span>
              <span>{{ nodes.data.value?.total ?? dash }}</span>
            </div>
            <div class="flex justify-between gap-3">
              <span class="text-muted-foreground">
                {{ $t('overview.expiresAt') }}
              </span>
              <span>
                {{ dateTimeText(data.license.expiresAt, zone) || dash }}
              </span>
            </div>
          </div>
        </a-card>

        <a-card
          v-if="usage.length > 0 || data.accounts"
          :title="$t('overview.usage')"
          data-testid="overview-kpis"
        >
          <RouterLink
            v-if="data.accounts"
            to="/cdn/customers"
            class="hover:text-primary flex items-center justify-between py-1 text-sm"
            data-testid="overview-accounts"
          >
            <span class="text-muted-foreground">
              {{ $t('overview.usageItem.customers') }}
            </span>
            <span class="text-base font-semibold">
              {{ data.accounts.customers }}
            </span>
          </RouterLink>
          <RouterLink
            v-for="item in usage"
            :key="item.key"
            :to="item.to"
            class="hover:text-primary flex items-center justify-between py-1 text-sm"
            :data-testid="`overview-kpi-${item.key}`"
          >
            <span class="text-muted-foreground">
              {{ $t(`overview.usageItem.${item.key}`) }}
            </span>
            <span class="text-base font-semibold">{{ item.value }}</span>
          </RouterLink>
        </a-card>
      </div>
    </div>
  </Page>
</template>
