<script setup lang="ts">
import type { SiteCertificateKind } from '@cdn/api';

import type { MySite } from '#/api';

import { computed, onMounted, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { formatDate } from '@vben/utils';

import {
  certificateFailureText,
  siteCertificateSummary,
  siteOriginSummary,
  siteProtections,
  siteProtocols,
  sitesToCsv,
} from '@cdn/api';

import {
  fetchAllMySites,
  fetchMyPackageNames,
  fetchMySiteChoices,
  myCertificateApi,
  mySiteApi,
  mySiteDefaultsApi,
  mySiteToolsApi,
  useMySites,
} from '#/api';
import { $t } from '#/locales';

import PackageListState from '../packages/package-list-state.vue';
import PackagePages from '../packages/package-pages.vue';
import SiteBatch from './site-batch.vue';
import SiteBatchUpdate from './site-batch-update.vue';
import SiteDefaults from './site-defaults.vue';
import SiteDns from './site-dns.vue';
import SiteDrawer from './site-drawer.vue';
import SiteGroups from './site-groups.vue';

const page = ref(1);
const pageSize = 20;
const sites = useMySites(page, pageSize);
const error = ref('');
const batchOpen = ref(false);
const groupsOpen = ref(false);
const defaultsOpen = ref(false);
const batchUpdateOpen = ref(false);
const selectedKeys = ref<string[]>([]);
const batchSites = ref<MySite[]>([]);
const batchGroups = ref<{ label: string; value: string }[]>([]);
const dnsOpen = ref(false);
const dnsSiteId = ref('');
const dnsAutoResolve = ref(false);

// M6-05 批量修改, 解析检测 and 导出.
async function openBatchUpdate() {
  error.value = '';
  batchSites.value = (sites.data.value?.items ?? []).filter((row) =>
    selectedKeys.value.includes(row.id ?? ''),
  );
  if (batchSites.value.length === 0) {
    error.value = $t('site.batchUpdateNone');
    return;
  }
  const choices = await fetchMySiteChoices();
  batchGroups.value = choices.groups;
  batchUpdateOpen.value = true;
}
function checkDns(row: MySite) {
  dnsAutoResolve.value = false;
  dnsSiteId.value = row.id ?? '';
  dnsOpen.value = true;
}
function resolveNewSite(id: string) {
  dnsAutoResolve.value = true;
  dnsSiteId.value = id;
  dnsOpen.value = true;
}
async function exportSites() {
  error.value = '';
  try {
    const rows = await fetchAllMySites();
    const labels = Object.fromEntries(
      [
        'domains',
        'group',
        'httpPorts',
        'httpsPorts',
        'origins',
        'package',
        'status',
      ].map((key) => [key, $t(`site.${key}`)]),
    );
    const blob = new Blob([`\uFEFF${sitesToCsv(rows, labels)}`], {
      type: 'text/csv;charset=utf-8',
    });
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = 'sites.csv';
    link.click();
    URL.revokeObjectURL(link.href);
  } catch (error_) {
    console.error(error_);
    error.value = $t('site.exportFailed');
  }
}
type Option = { label: string; value: string };
const groupOptions = ref<Option[]>([]);
const packageOptions = ref<Option[]>([]);
async function openBatch() {
  const choices = await fetchMySiteChoices();
  groupOptions.value = choices.groups;
  packageOptions.value = choices.packages;
  batchOpen.value = true;
}
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: SiteDrawer,
  onOpenChange(open) {
    if (!open) void sites.refetch();
  },
});
const columns = [
  { dataIndex: 'domains', title: $t('site.listSite'), width: 230 },
  { dataIndex: 'status', title: $t('site.status'), width: 90 },
  { dataIndex: 'access', title: $t('site.listAccess'), width: 190 },
  { dataIndex: 'origin', title: $t('site.listOrigin'), width: 130 },
  { dataIndex: 'protection', title: $t('site.listProtection'), width: 90 },
  { dataIndex: 'package', title: $t('site.package'), width: 110 },
  {
    dataIndex: 'action',
    fixed: 'right' as const,
    title: $t('site.actions'),
    width: 190,
  },
];
// 套餐名读不到时仍显示编号。
const packageNames = ref(new Map<string, string>());
async function loadPackageNames() {
  try {
    packageNames.value = await fetchMyPackageNames();
  } catch (error_) {
    console.error(error_);
  }
}
onMounted(loadPackageNames);
// 证书状态的标签颜色。
const certificateColors: Record<SiteCertificateKind, string> = {
  bound: 'blue',
  expired: 'red',
  expiring: 'orange',
  failed: 'red',
  issuing: 'blue',
  none: 'default',
  renewing: 'blue',
  unbound: 'orange',
  valid: 'green',
};
const certificateUntil = (row: MySite) => {
  const { notAfter } = siteCertificateSummary(row);
  return notAfter
    ? $t('site.listCertUntil', { date: formatDate(notAfter, 'YYYY-MM-DD') })
    : '';
};
// 失败原因直接列在表格上方，不用把鼠标移到标签上才能看到。
const certificateFailures = computed(() =>
  (sites.data.value?.items ?? []).flatMap((row) => {
    const { error: raw } = siteCertificateSummary(row);
    return raw
      ? [
          {
            domain: (row.domains ?? []).join(', '),
            id: row.id,
            text: certificateFailureText(raw, $t),
          },
        ]
      : [];
  }),
);
const enabled = (row: MySite) => row.status === 'SITE_STATUS_ENABLED';
// The administrator lock is not the customer's to lift. / R-SITE-12
const locked = (row: MySite) =>
  (row.disableReasons ?? []).includes('SITE_DISABLE_REASON_ADMIN_LOCK');

function edit(id?: string) {
  drawer.setData({ id, onCreated: resolveNewSite });
  drawer.open();
}
const notice = ref('');
// M6-07 / R-CERT-04: issue, bind and turn HTTPS on in one step.
async function applyCertificate(row: MySite) {
  notice.value = '';
  await run(async () => {
    await myCertificateApi.applySite(row.id ?? '');
    notice.value = $t('site.certificateApplied');
  });
}
async function run(action: () => Promise<unknown>) {
  error.value = '';
  try {
    await action();
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  }
  await sites.refetch();
}
</script>

<template>
  <Page auto-content-height :title="$t('site.title')">
    <a-card data-testid="user-sites">
      <a-space class="mb-4" wrap>
        <a-button type="primary" data-testid="user-site-create" @click="edit()">
          {{ $t('site.create') }}
        </a-button>
        <a-button data-testid="user-site-batch" @click="openBatch()">
          {{ $t('site.batchCreate') }}
        </a-button>
        <a-button data-testid="user-site-groups" @click="groupsOpen = true">
          {{ $t('site.groups') }}
        </a-button>
        <a-button data-testid="user-site-defaults" @click="defaultsOpen = true">
          {{ $t('site.defaults') }}
        </a-button>
        <a-button data-testid="user-site-batch-update" @click="openBatchUpdate">
          {{ $t('site.batchUpdate') }}
        </a-button>
        <a-button data-testid="user-site-export" @click="exportSites">
          {{ $t('site.export') }}
        </a-button>
        <a-button :loading="sites.isFetching.value" @click="sites.refetch()">
          {{ $t('site.refresh') }}
        </a-button>
      </a-space>
      <a-alert
        v-if="notice"
        class="mb-4"
        type="success"
        :message="notice"
        data-testid="user-sites-notice"
      />
      <a-alert
        v-if="error"
        class="mb-4"
        type="error"
        :message="error"
        data-testid="user-sites-action-error"
      />
      <a-alert
        v-if="certificateFailures.length > 0"
        class="mb-4"
        type="error"
        show-icon
        :message="$t('site.certFailedTitle')"
        data-testid="user-sites-certificate-failures"
      >
        <template #description>
          <div v-for="failure in certificateFailures" :key="failure.id">
            <span class="font-medium">{{ failure.domain }}</span>
            {{ failure.text }}
          </div>
        </template>
      </a-alert>
      <PackageListState
        :empty="!sites.data.value?.items.length"
        :empty-text="$t('site.empty')"
        :failed="sites.isError.value"
        :loading="sites.isPending.value"
        test-id="user-sites"
        @retry="sites.refetch()"
      >
        <a-table
          row-key="id"
          :columns="columns"
          :data-source="sites.data.value?.items ?? []"
          :pagination="false"
          :row-selection="{
            selectedRowKeys: selectedKeys,
            onChange: (keys: (number | string)[]) =>
              (selectedKeys = keys.map(String)),
          }"
          :scroll="{ x: 1030 }"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'domains'">
              <div v-for="domain in record.domains" :key="domain">
                {{ domain }}
              </div>
              <code class="text-muted-foreground whitespace-nowrap text-xs">
                {{ record.cname }}
              </code>
            </template>
            <template v-else-if="column.dataIndex === 'package'">
              {{
                packageNames.get(String(record.userPackageId)) ||
                `#${record.userPackageId}`
              }}
            </template>
            <template v-else-if="column.dataIndex === 'access'">
              <div class="flex flex-wrap items-center gap-1">
                <a-tag v-for="item in siteProtocols(record)" :key="item.label">
                  {{ item.label }} {{ item.ports }}
                </a-tag>
                <a-tag
                  :color="
                    certificateColors[siteCertificateSummary(record).kind]
                  "
                  :title="
                    certificateFailureText(
                      siteCertificateSummary(record).error,
                      $t,
                    )
                  "
                  :data-testid="`site-certificate-state-${record.id}`"
                >
                  {{
                    $t(`site.listCert.${siteCertificateSummary(record).kind}`)
                  }}
                </a-tag>
              </div>
              <div
                v-if="certificateUntil(record)"
                class="text-muted-foreground text-xs"
              >
                {{ certificateUntil(record) }}
              </div>
            </template>
            <template v-else-if="column.dataIndex === 'origin'">
              <div>{{ siteOriginSummary(record).first }}</div>
              <div
                v-if="siteOriginSummary(record).more"
                class="text-muted-foreground text-xs"
              >
                {{
                  $t('site.listOriginMore', {
                    n: siteOriginSummary(record).more,
                  })
                }}
              </div>
            </template>
            <template v-else-if="column.dataIndex === 'protection'">
              <a-tag
                v-for="name in siteProtections(record)"
                :key="name"
                color="blue"
              >
                {{ name }}
              </a-tag>
              <span
                v-if="siteProtections(record).length === 0"
                class="text-muted-foreground"
              >
                {{ $t('site.listNone') }}
              </span>
            </template>
            <template v-else-if="column.dataIndex === 'status'">
              <a-tag :color="enabled(record) ? 'green' : 'default'">
                {{ $t(`site.enum.${record.status}`) }}
              </a-tag>
              <a-tag
                v-for="reason in record.disableReasons ?? []"
                :key="reason"
              >
                {{ $t(`site.enum.${reason}`) }}
              </a-tag>
            </template>
            <a-space
              v-else-if="column.dataIndex === 'action'"
              class="site-actions"
              :size="[0, 0]"
              wrap
            >
              <a-button
                type="link"
                :data-testid="`user-site-edit-${record.id}`"
                @click="edit(record.id)"
              >
                {{ $t('site.editShort') }}
              </a-button>
              <a-button
                type="link"
                :disabled="locked(record)"
                @click="
                  run(() => mySiteApi.setEnabled(record, !enabled(record)))
                "
              >
                {{ $t(enabled(record) ? 'site.disable' : 'site.enable') }}
              </a-button>
              <a-button
                type="link"
                :data-testid="`user-site-dns-${record.id}`"
                @click="checkDns(record)"
              >
                {{ $t('site.dnsCheck') }}
              </a-button>
              <a-popconfirm
                :title="$t('site.confirmApplyCertificate')"
                @confirm="applyCertificate(record)"
              >
                <a-button
                  type="link"
                  :data-testid="`user-site-apply-certificate-${record.id}`"
                >
                  {{ $t('site.applyCertificate') }}
                </a-button>
              </a-popconfirm>
              <a-popconfirm
                :title="$t('site.confirmDelete')"
                @confirm="run(() => mySiteApi.remove(record))"
              >
                <a-button type="link" danger>
                  {{ $t('site.delete') }}
                </a-button>
              </a-popconfirm>
            </a-space>
          </template>
        </a-table>
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="sites.data.value?.total ?? 0"
        @change="page = $event"
      />
    </a-card>
    <Drawer />
    <SiteBatch
      v-model:open="batchOpen"
      :groups="groupOptions"
      :packages="packageOptions"
      :submit="mySiteApi.batchCreate"
      @done="sites.refetch()"
    />
    <SiteGroups v-model:open="groupsOpen" @changed="sites.refetch()" />
    <SiteDefaults v-model:open="defaultsOpen" :api="mySiteDefaultsApi" />
    <SiteBatchUpdate
      v-model:open="batchUpdateOpen"
      :api="mySiteToolsApi"
      :groups="batchGroups"
      :sites="batchSites"
      @done="sites.refetch()"
    />
    <SiteDns
      v-model:open="dnsOpen"
      :api="mySiteToolsApi"
      :auto-resolve="dnsAutoResolve"
      :site-id="dnsSiteId"
    />
  </Page>
</template>

<style scoped>
.site-actions :deep(.ant-btn-link) {
  padding: 0 6px;
}
</style>
