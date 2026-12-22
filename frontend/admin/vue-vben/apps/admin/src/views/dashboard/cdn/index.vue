<script setup lang="ts">
import type { CdnIconName, CdnTone } from '@vben/icons/cdn';

import { computed } from 'vue';

import { useAccess } from '@vben/access';
import { Page } from '@vben/common-ui';
import {
  AccountHero,
  CardTitle,
  CdnIcon,
  cdnTones,
  IconChip,
  StatusPill,
} from '@vben/icons/cdn';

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
  const list: {
    icon: CdnIconName;
    level: 'error' | 'warning';
    text: string;
    to: string;
  }[] = [];
  const n = nodes.data.value;
  const c = certs.data.value;
  const t = taskCounts.value;
  if (n && n.offline > 0)
    list.push({
      icon: 'server',
      level: 'error',
      text: $t('overview.attOffline', { n: n.offline }),
      to: '/cdn/nodes',
    });
  if (t && t.failed > 0)
    list.push({
      icon: 'clock',
      level: 'error',
      text: $t('overview.attFailedTasks', { n: t.failed }),
      to: '/cdn/tasks',
    });
  if (t && t.retry > 0)
    list.push({
      icon: 'clock',
      level: 'warning',
      text: $t('overview.attRetryTasks', { n: t.retry }),
      to: '/cdn/tasks',
    });
  if (c && c.failed > 0)
    list.push({
      icon: 'certificate',
      level: 'error',
      text: $t('overview.attCertFailed', { n: c.failed }),
      to: '/cdn/certificates',
    });
  if (c && c.expiring > 0)
    list.push({
      icon: 'certificate',
      level: 'warning',
      text: $t('overview.attCertExpiring', { n: c.expiring }),
      to: '/cdn/certificates',
    });
  if (!licenseOk.value)
    list.push({
      icon: 'shield',
      level: 'warning',
      text: $t('overview.attLicense'),
      to: '/cdn/license',
    });
  if (data.value && !dbOk.value)
    list.push({
      icon: 'database',
      level: 'error',
      text: $t('overview.attDb'),
      to: '/analytics',
    });
  return list;
});

const taskColor = computed<CdnTone>(() => {
  if (taskCounts.value?.failed) return 'red';
  return taskCounts.value?.retry ? 'orange' : 'green';
});

// 节点用量条：授权上限和当前节点数都拿到时才显示。
const nodeUsage = computed(() => {
  const limit = Number(data.value?.license?.nodeLimit ?? 0);
  const total = nodes.data.value?.total;
  if (!limit || total === undefined) return undefined;
  return Math.min(100, (Number(total) / limit) * 100);
});

const lastLogin = computed(() => summary.data.value?.lastLogin);
const logsState = computed(() => summary.data.value?.system?.logs);
const stateColor = (state?: string): CdnTone => {
  if (state === 'AVAILABLE') return 'green';
  if (state === 'DEGRADED') return 'orange';
  return state === 'UNAVAILABLE' ? 'red' : 'gray';
};
const nodeColor = computed<CdnTone>(() => {
  const n = nodes.data.value;
  if (!n || n.enabled === 0) return 'gray';
  return n.offline > 0 ? 'red' : 'green';
});

const usage = computed(() => {
  const value = summary.data.value?.usage;
  return [
    {
      icon: 'globe' as const,
      key: 'domains',
      to: '/cdn/sites',
      tone: 'cyan' as const,
      value: value?.domains,
    },
    {
      icon: 'port' as const,
      key: 'streams',
      to: '/cdn/streams',
      tone: 'violet' as const,
      value: value?.streams,
    },
    {
      icon: 'certificate' as const,
      key: 'certificates',
      to: '/cdn/certificates',
      tone: 'green' as const,
      value: value?.certificates,
    },
    {
      icon: 'cart' as const,
      key: 'sold',
      to: '/cdn/user-packages',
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
        <AccountHero
          :name="data.account.nickname || data.account.username"
          data-testid="overview-account"
        >
          <div class="text-lg font-semibold">
            {{
              $t('overview.greeting', {
                name: data.account.nickname || data.account.username,
              })
            }}
          </div>
          <div class="text-xs opacity-80">
            {{ $t('overview.accountId') }}：{{ data.account.id }}
          </div>
          <template #footer>
            <dl class="mb-3 mt-4 space-y-1 rounded-lg bg-white/10 p-3 text-sm">
              <div class="flex justify-between gap-3">
                <dt class="flex shrink-0 items-center gap-1.5 opacity-85">
                  <CdnIcon name="clock" :size="13" />
                  {{ $t('overview.lastLogin') }}
                </dt>
                <dd class="m-0 text-right">
                  {{ dateTimeText(lastLogin?.time, zone) || dash }}
                </dd>
              </div>
              <div class="flex justify-between gap-3">
                <dt class="flex shrink-0 items-center gap-1.5 opacity-85">
                  <CdnIcon name="pin" :size="13" />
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
              class="!border-0 !bg-white !text-[#1668dc]"
              data-testid="admin-overview-refresh"
              :loading="isFetching"
              @click="refreshAll"
            >
              {{ $t('overview.refresh') }}
            </a-button>
          </template>
        </AccountHero>

        <a-card v-if="attention.length > 0" data-testid="overview-attention">
          <template #title>
            <CardTitle icon="alert" tone="orange">
              {{ $t('overview.attention') }}
            </CardTitle>
          </template>
          <ul class="m-0 list-none space-y-2 p-0">
            <li
              v-for="item in attention"
              :key="item.text"
              class="flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm"
              :class="
                item.level === 'error' ? 'bg-red-500/10' : 'bg-amber-500/10'
              "
            >
              <span
                class="flex"
                :style="{
                  color:
                    item.level === 'error' ? cdnTones.red : cdnTones.orange,
                }"
              >
                <CdnIcon :name="item.icon" />
              </span>
              <span class="flex-1">{{ item.text }}</span>
              <RouterLink :to="item.to" class="text-primary shrink-0">
                {{ $t('overview.details') }}
              </RouterLink>
            </li>
          </ul>
        </a-card>

        <a-card data-testid="overview-system">
          <template #title>
            <CardTitle icon="server" tone="blue">
              {{ $t('overview.system') }}
            </CardTitle>
          </template>
          <template #extra>
            <a-button
              size="small"
              :loading="summary.isFetching.value"
              @click="refreshAll"
            >
              {{ $t('overview.checkNow') }}
            </a-button>
          </template>
          <div class="space-y-3 text-sm">
            <div class="flex items-center justify-between gap-2">
              <span class="flex items-center gap-2.5">
                <IconChip name="database" size="sm" />
                {{ $t('overview.master') }}
              </span>
              <StatusPill dot :tone="dbOk ? 'green' : 'red'">
                {{ $t(`overview.state.${dbOk ? 'AVAILABLE' : 'UNAVAILABLE'}`) }}
              </StatusPill>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="flex items-center gap-2.5">
                <IconChip name="list" size="sm" />
                Elasticsearch
              </span>
              <StatusPill dot :tone="stateColor(logsState)">
                {{ logsState ? $t(`overview.state.${logsState}`) : dash }}
              </StatusPill>
            </div>
            <div
              v-if="data.tasks"
              class="flex items-center justify-between gap-2"
              data-testid="overview-tasks"
            >
              <span class="flex items-center gap-2.5">
                <IconChip name="clock" size="sm" />
                {{ $t('overview.tasks') }}
              </span>
              <RouterLink to="/cdn/tasks">
                <StatusPill dot :tone="taskColor">
                  {{
                    $t('overview.taskState', {
                      failed: taskCounts?.failed ?? 0,
                      retry: taskCounts?.retry ?? 0,
                    })
                  }}
                </StatusPill>
              </RouterLink>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="flex items-center gap-2.5">
                <IconChip name="cpu" size="sm" />
                {{ $t('overview.agents') }}
              </span>
              <StatusPill dot :tone="nodeColor">
                {{
                  nodes.data.value
                    ? $t('overview.agentsOnline', {
                        online: nodes.data.value.online,
                        enabled: nodes.data.value.enabled,
                      })
                    : dash
                }}
              </StatusPill>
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

        <a-card v-if="data.license" data-testid="overview-license">
          <template #title>
            <CardTitle icon="shield" tone="green">
              {{ $t('overview.license') }}
            </CardTitle>
          </template>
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
          <div class="space-y-3 text-sm">
            <div class="flex items-center justify-between gap-2">
              <span class="flex items-center gap-2.5">
                <IconChip name="shield" size="sm" />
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
            <div class="flex justify-between gap-2">
              <span class="flex items-center gap-2.5">
                <IconChip name="server" size="sm" />
                {{ $t('overview.nodeLimit') }}
              </span>
              <span>{{ data.license.nodeLimit ?? dash }}</span>
            </div>
            <div>
              <div class="flex justify-between gap-2">
                <span class="flex items-center gap-2.5">
                  <IconChip name="cpu" size="sm" />
                  {{ $t('overview.nodeCount') }}
                </span>
                <span>{{ nodes.data.value?.total ?? dash }}</span>
              </div>
              <div
                v-if="nodeUsage !== undefined"
                class="bg-accent mt-2 h-[7px] overflow-hidden rounded"
              >
                <div
                  class="h-full rounded bg-gradient-to-r from-[#1668dc] to-[#4fb0f5]"
                  :style="{ width: `${nodeUsage}%` }"
                ></div>
              </div>
            </div>
            <div class="flex justify-between gap-3">
              <span class="flex items-center gap-2.5">
                <IconChip name="clock" size="sm" />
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
          data-testid="overview-kpis"
        >
          <template #title>
            <CardTitle icon="pie" tone="cyan">
              {{ $t('overview.usage') }}
            </CardTitle>
          </template>
          <div class="grid grid-cols-2 gap-2.5">
            <RouterLink
              v-if="data.accounts"
              to="/cdn/customers"
              class="flex items-center gap-2.5 rounded-lg px-3 py-2.5"
              :style="tint('blue')"
              data-testid="overview-accounts"
            >
              <IconChip name="users" />
              <span class="text-foreground">
                <span class="block text-lg font-semibold tabular-nums">
                  {{ data.accounts.customers }}
                </span>
                <span class="text-muted-foreground text-xs">
                  {{ $t('overview.usageItem.customers') }}
                </span>
              </span>
            </RouterLink>
            <RouterLink
              v-for="item in usage"
              :key="item.key"
              :to="item.to"
              class="flex items-center gap-2.5 rounded-lg px-3 py-2.5"
              :style="tint(item.tone)"
              :data-testid="`overview-kpi-${item.key}`"
            >
              <IconChip :name="item.icon" :tone="item.tone" />
              <span class="text-foreground">
                <span class="block text-lg font-semibold tabular-nums">
                  {{ item.value }}
                </span>
                <span class="text-muted-foreground text-xs">
                  {{ $t(`overview.usageItem.${item.key}`) }}
                </span>
              </span>
            </RouterLink>
          </div>
        </a-card>
      </div>
    </div>
  </Page>
</template>
