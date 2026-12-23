<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnSite } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { sitesToCsv } from '@cdn/api';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  applyCdnSiteCertificate,
  batchCreateCdnSites,
  cdnSiteDefaultsApi,
  cdnSiteToolsApi,
  deleteCdnSite,
  fetchAllCdnSites,
  fetchCdnSites,
  PaginationQuery,
  setCdnSiteEnabled,
} from '#/api';
import { $t } from '#/locales';
import { ownerColumn, withOwnerNames } from '#/utils/owner-name';
import { fetchOwnerOptions, fetchPackageOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import SiteBatch from './site-batch.vue';
import SiteBatchUpdate from './site-batch-update.vue';
import SiteDefaults from './site-defaults.vue';
import SiteDns from './site-dns.vue';
import SiteDrawer from './site-drawer.vue';

const error = ref('');
const batchOpen = ref(false);
const defaultsOpen = ref(false);
const batchUpdateOpen = ref(false);
const batchSites = ref<CdnSite[]>([]);
const dnsOpen = ref(false);
const dnsSiteId = ref('');
const gridOptions: VxeGridProps<CdnSite> = {
  height: 'auto',
  rowConfig: { keyField: 'id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await withOwnerNames(
            await fetchCdnSites(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                formValues: {
                  domain: values.domain?.trim(),
                  userId: values.userId?.trim(),
                  userPackageId: values.userPackageId?.trim(),
                },
                orderBy: ['-id'],
              }),
            ),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('site.loadFailed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { type: 'checkbox', width: 45 },
    // 列宽合计控制在 1440 像素屏幕的表格宽度内。 / Fit a 1440px screen.
    { field: 'id', title: $t('cdn.id'), width: 60 },
    {
      field: 'domains',
      title: $t('site.domains'),
      minWidth: 150,
      slots: { default: 'domains' },
    },
    { field: 'cname', title: 'CNAME', minWidth: 150 },
    {
      field: 'userId',
      title: $t('site.userId'),
      minWidth: 120,
      formatter: ownerColumn,
    },
    { field: 'userPackageId', title: $t('site.package'), width: 80 },
    {
      field: 'status',
      title: $t('site.status'),
      minWidth: 90,
      slots: { default: 'status' },
    },
    {
      field: 'updatedAt',
      title: $t('nodes.updated'),
      formatter: 'formatDateTime',
      width: 160,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      // 五个操作一行放得下（按钮内边距收窄）。 / Five actions on one row.
      width: 250,
      className: 'site-actions',
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      { fieldName: 'domain', component: 'Input', label: $t('site.domains') },
      { fieldName: 'userId', component: 'Input', label: $t('site.userId') },
      {
        fieldName: 'userPackageId',
        component: 'Input',
        label: $t('site.package'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: SiteDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnSite) {
  drawer.setData({ id: row?.id });
  drawer.open();
}
async function run(action: () => Promise<unknown>) {
  error.value = '';
  try {
    await action();
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  }
}
const enabled = (row: CdnSite) => row.status === 'SITE_STATUS_ENABLED';

// M6-05 批量修改, 解析检测 and 导出.
function openBatchUpdate() {
  batchSites.value = (grid.grid?.getCheckboxRecords() ?? []) as CdnSite[];
  if (batchSites.value.length === 0) {
    error.value = $t('site.batchUpdateNone');
    return;
  }
  batchUpdateOpen.value = true;
}
function checkDns(row: CdnSite) {
  dnsSiteId.value = row.id ?? '';
  dnsOpen.value = true;
}
async function exportSites() {
  error.value = '';
  try {
    const values = (await grid.formApi.getValues()) as Record<string, string>;
    const rows = await fetchAllCdnSites({
      domain: values.domain?.trim(),
      userId: values.userId?.trim(),
      userPackageId: values.userPackageId?.trim(),
    });
    const labels = Object.fromEntries(
      [
        'domains',
        'group',
        'httpPorts',
        'httpsPorts',
        'origins',
        'package',
        'status',
        'userId',
      ].map((key) => [key, $t(`site.${key}`)]),
    );
    const blob = new Blob([`\uFEFF${sitesToCsv(rows, labels, true)}`], {
      type: 'text/csv;charset=utf-8',
    });
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = 'sites.csv';
    link.click();
    URL.revokeObjectURL(link.href);
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('site.exportFailed');
  }
}
const notice = ref('');
// M6-07 / R-CERT-04: issue, bind and turn HTTPS on in one step.
async function applyCertificate(row: CdnSite) {
  notice.value = '';
  await run(async () => {
    await applyCdnSiteCertificate(row.id ?? '');
    notice.value = $t('site.certificateApplied');
  });
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="sites-error"
    />
    <a-alert
      v-if="notice"
      type="success"
      :message="notice"
      data-testid="sites-notice"
    />
    <Grid :table-title="$t('site.title')" data-testid="sites-grid">
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:site:manage']"
          type="primary"
          data-testid="site-create"
          @click="edit()"
        >
          {{ $t('site.create') }}
        </a-button>
        <a-button
          v-access:code="['cdn:site:manage']"
          class="ml-2"
          data-testid="site-batch-open"
          @click="batchOpen = true"
        >
          {{ $t('site.batchCreate') }}
        </a-button>
        <a-button
          v-access:code="['cdn:site:manage']"
          class="ml-2"
          data-testid="site-defaults-open"
          @click="defaultsOpen = true"
        >
          {{ $t('site.defaults') }}
        </a-button>
        <a-button
          v-access:code="['cdn:site:manage']"
          class="ml-2"
          data-testid="site-batch-update-open"
          @click="openBatchUpdate"
        >
          {{ $t('site.batchUpdate') }}
        </a-button>
        <a-button class="ml-2" data-testid="site-export" @click="exportSites">
          {{ $t('site.export') }}
        </a-button>
      </template>
      <template #domains="{ row }">
        <span>{{ row.domains?.[0] }}</span>
        <a-tag v-if="(row.domains?.length ?? 0) > 1" class="ml-2">
          +{{ row.domains.length - 1 }}
        </a-tag>
      </template>
      <template #status="{ row }">
        <a-tag :color="enabled(row) ? 'green' : 'default'">
          {{ $t(`site.enum.${row.status}`) }}
        </a-tag>
        <a-tag v-for="reason in row.disableReasons ?? []" :key="reason">
          {{ $t(`site.enum.${reason}`) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          v-access:code="['cdn:site:manage']"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('cdn.edit')"
          data-testid="site-edit"
          @click="edit(row)"
        />
        <a-button
          v-access:code="['cdn:site:manage']"
          type="link"
          data-testid="site-toggle"
          @click="run(() => setCdnSiteEnabled(row, !enabled(row)))"
        >
          {{ $t(enabled(row) ? 'site.disable' : 'site.enable') }}
        </a-button>
        <a-button
          type="link"
          data-testid="site-dns-check"
          @click="checkDns(row)"
        >
          {{ $t('site.dnsCheck') }}
        </a-button>
        <a-popconfirm
          :title="$t('site.confirmApplyCertificate')"
          @confirm="applyCertificate(row)"
        >
          <a-button
            v-access:code="['cdn:certificate:manage']"
            type="link"
            data-testid="site-apply-certificate"
          >
            {{ $t('site.applyCertificate') }}
          </a-button>
        </a-popconfirm>
        <a-popconfirm
          :title="$t('site.confirmDelete')"
          @confirm="run(() => deleteCdnSite(row))"
        >
          <a-button
            v-access:code="['cdn:site:manage']"
            type="link"
            danger
            :icon="h(LucideTrash2)"
            :aria-label="$t('cdn.delete')"
            data-testid="site-delete"
          />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
    <SiteBatch
      v-model:open="batchOpen"
      admin
      :groups="[]"
      :owner-options="fetchOwnerOptions"
      :package-options="fetchPackageOptions"
      :submit="batchCreateCdnSites"
      @done="grid.reload()"
    />
    <SiteDefaults v-model:open="defaultsOpen" admin :api="cdnSiteDefaultsApi" />
    <SiteBatchUpdate
      v-model:open="batchUpdateOpen"
      :api="cdnSiteToolsApi"
      :sites="batchSites"
      @done="grid.reload()"
    />
    <SiteDns
      v-model:open="dnsOpen"
      :api="cdnSiteToolsApi"
      :site-id="dnsSiteId"
    />
  </Page>
</template>
<style scoped>
:deep(.site-actions .ant-btn-link) {
  padding-inline: 4px;
}
</style>
