<script setup lang="ts">
import { computed } from 'vue';

import { Page } from '@vben/common-ui';

import {
  licenseDate,
  licenseModeColor,
  licenseModeName,
  useAdminOverview,
  useOverviewCertificates,
  useOverviewNodes,
  useOverviewSites,
  useOverviewUserPackages,
} from '#/api';
import { $t } from '#/locales';

const { data, isPending, isFetching, isError, refetch } = useAdminOverview();
const nodes = useOverviewNodes();
const sites = useOverviewSites();
const certs = useOverviewCertificates();
const packages = useOverviewUserPackages();

// 任务计数在接口里是字符串（protojson uint64），统一转成数字。
const taskCounts = computed(() => {
  const raw = data.value?.tasks;
  if (!raw) return undefined;
  const num = (v: unknown) => Number(v ?? 0) || 0;
  return {
    pending: num(raw.pending),
    running: num(raw.running),
    retry: num(raw.retry),
    failed: num(raw.failed),
  };
});

const dash = '—';
function failedHint(failed: boolean) {
  return failed ? $t('overview.metricUnavailable') : '';
}
const dbOk = computed(() => data.value?.databaseStatus === 'AVAILABLE');
const licenseOk = computed(() => {
  const mode = data.value?.license?.runtime?.mode;
  return !mode || mode === 'LICENSE_RUN_MODE_FULL';
});

// KPI 卡片：读取失败显示“—”，不显示 0。
const tiles = computed(() => {
  const n = nodes.data.value;
  const s = sites.data.value;
  const c = certs.data.value;
  const p = packages.data.value;
  const t = taskCounts.value;
  return [
    {
      key: 'nodes',
      label: $t('overview.kpiNodes'),
      value: n ? `${n.online}` : dash,
      hint: n
        ? $t('overview.kpiNodesHint', { enabled: n.enabled, total: n.total })
        : failedHint(nodes.isError.value),
      danger: !!n && n.offline > 0,
      to: '/cdn/nodes',
    },
    {
      key: 'sites',
      label: $t('overview.kpiSites'),
      value: s ? `${s.total}` : dash,
      hint: s
        ? $t('overview.kpiSitesHint', { enabled: s.enabled, total: s.total })
        : failedHint(sites.isError.value),
      to: '/cdn/sites',
    },
    {
      key: 'customers',
      label: $t('overview.kpiCustomers'),
      value: data.value?.accounts ? `${data.value.accounts.customers}` : dash,
      hint: '',
      to: '/cdn/customers',
    },
    {
      key: 'packages',
      label: $t('overview.kpiPackages'),
      value: p ? `${p.active}` : dash,
      hint: p
        ? $t('overview.kpiPackagesHint', {
            total: p.total,
            disabled: p.disabled,
          })
        : failedHint(packages.isError.value),
      to: '/cdn/user-packages',
    },
    {
      key: 'certs',
      label: $t('overview.kpiCerts'),
      value: c ? `${c.total}` : dash,
      hint: c
        ? $t('overview.kpiCertsHint', {
            expiring: c.expiring,
            failed: c.failed,
          })
        : failedHint(certs.isError.value),
      danger: !!c && (c.expiring > 0 || c.failed > 0),
      to: '/cdn/certificates',
    },
    {
      key: 'tasks',
      label: $t('overview.kpiTasks'),
      value: t ? `${t.pending + t.running}` : dash,
      hint: t
        ? $t('overview.kpiTasksHint', { retry: t.retry, failed: t.failed })
        : '',
      danger: !!t && t.failed > 0,
      to: '/cdn/tasks',
    },
  ];
});

// 需要关注：只列真实存在的问题，并给出跳转。
const attention = computed(() => {
  const list: { level: 'error' | 'warning'; text: string; to: string }[] = [];
  const n = nodes.data.value;
  const c = certs.data.value;
  const t = taskCounts.value;
  if (n && n.offline > 0)
    list.push({
      text: $t('overview.attOffline', { n: n.offline }),
      to: '/cdn/nodes',
      level: 'error',
    });
  if (t && t.failed > 0)
    list.push({
      text: $t('overview.attFailedTasks', { n: t.failed }),
      to: '/cdn/tasks',
      level: 'error',
    });
  if (t && t.retry > 0)
    list.push({
      text: $t('overview.attRetryTasks', { n: t.retry }),
      to: '/cdn/tasks',
      level: 'warning',
    });
  if (c && c.failed > 0)
    list.push({
      text: $t('overview.attCertFailed', { n: c.failed }),
      to: '/cdn/certificates',
      level: 'error',
    });
  if (c && c.expiring > 0)
    list.push({
      text: $t('overview.attCertExpiring', { n: c.expiring }),
      to: '/cdn/certificates',
      level: 'warning',
    });
  if (!licenseOk.value)
    list.push({
      text: $t('overview.attLicense'),
      to: '/cdn/license',
      level: 'warning',
    });
  if (data.value && !dbOk.value)
    list.push({
      text: $t('overview.attDb'),
      to: '/cdn/overview',
      level: 'error',
    });
  return list;
});

const quickLinks = [
  { label: 'overview.linkNodes', to: '/cdn/nodes' },
  { label: 'overview.linkSites', to: '/cdn/sites' },
  { label: 'overview.linkCustomers', to: '/cdn/customers' },
  { label: 'overview.linkPackages', to: '/cdn/packages' },
  { label: 'overview.linkFinance', to: '/cdn/finance' },
  { label: 'overview.linkTasks', to: '/cdn/tasks' },
];

function refreshAll() {
  void refetch();
  void nodes.refetch();
  void sites.refetch();
  void certs.refetch();
  void packages.refetch();
}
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
      <template v-else>
        <a-card data-testid="admin-overview-success">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <a-typography-title :level="3" class="!mb-1">
                {{
                  $t('overview.greeting', {
                    name: data.account.nickname || data.account.username,
                  })
                }}
              </a-typography-title>
              <div
                class="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-sm"
              >
                <span>{{ $t('overview.version') }}：{{ data.version }}</span>
                <span class="flex items-center gap-1.5">
                  <span
                    class="inline-block size-2 rounded-full"
                    :class="dbOk ? 'bg-green-500' : 'bg-red-500'"
                  ></span>
                  {{ $t('overview.database') }}：{{
                    $t(`overview.${dbOk ? 'available' : 'unavailable'}`)
                  }}
                </span>
                <span v-if="data.license" class="flex items-center gap-1.5">
                  {{ $t('overview.license') }}：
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
                  <span>
                    {{ $t('overview.expiresAt') }}
                    {{
                      licenseDate(data.license.expiresAt, data.license.timeZone)
                    }}
                  </span>
                </span>
              </div>
            </div>
            <a-button
              data-testid="admin-overview-refresh"
              :loading="isFetching"
              @click="refreshAll"
            >
              {{ $t('overview.refresh') }}
            </a-button>
          </div>
        </a-card>

        <div
          class="grid grid-cols-2 gap-4 md:grid-cols-3 xl:grid-cols-6"
          data-testid="overview-kpis"
        >
          <RouterLink
            v-for="tile in tiles"
            :key="tile.key"
            :to="tile.to"
            class="bg-card border-border hover:border-primary block rounded-lg border px-4 py-4 transition-colors"
            :data-testid="`overview-kpi-${tile.key}`"
          >
            <div class="text-muted-foreground text-xs">{{ tile.label }}</div>
            <div
              class="mt-1 text-3xl font-semibold tracking-tight"
              :class="tile.danger ? 'text-red-500' : ''"
            >
              {{ tile.value }}
            </div>
            <div class="text-muted-foreground mt-1 min-h-4 text-xs">
              {{ tile.hint }}
            </div>
          </RouterLink>
        </div>

        <a-row :gutter="[16, 16]">
          <a-col :xs="24" :lg="16">
            <a-card
              :title="$t('overview.attention')"
              data-testid="overview-attention"
            >
              <a-empty
                v-if="attention.length === 0"
                :image="false"
                :description="$t('overview.attentionNone')"
              />
              <ul v-else class="m-0 list-none space-y-2 p-0">
                <li
                  v-for="item in attention"
                  :key="item.text"
                  class="bg-accent/40 flex items-center justify-between rounded-md px-3 py-2"
                >
                  <span class="flex items-center gap-2 text-sm">
                    <span
                      class="inline-block size-2 rounded-full"
                      :class="
                        item.level === 'error' ? 'bg-red-500' : 'bg-amber-500'
                      "
                    ></span>
                    {{ item.text }}
                  </span>
                  <RouterLink :to="item.to" class="text-sm">
                    {{ $t('overview.details') }}
                  </RouterLink>
                </li>
              </ul>
            </a-card>
          </a-col>
          <a-col :xs="24" :lg="8">
            <a-card
              :title="$t('overview.quickLinks')"
              data-testid="overview-links"
            >
              <div class="grid grid-cols-2 gap-2">
                <RouterLink
                  v-for="link in quickLinks"
                  :key="link.to"
                  :to="link.to"
                  class="bg-accent/40 hover:bg-accent rounded-md px-3 py-2 text-center text-sm transition-colors"
                >
                  {{ $t(link.label) }}
                </RouterLink>
              </div>
            </a-card>
          </a-col>
        </a-row>
      </template>
    </a-space>
  </Page>
</template>
