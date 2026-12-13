<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnSite } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  batchCreateCdnSites,
  deleteCdnSite,
  fetchCdnSites,
  PaginationQuery,
  setCdnSiteEnabled,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import SiteBatch from './site-batch.vue';
import SiteDrawer from './site-drawer.vue';

const error = ref('');
const batchOpen = ref(false);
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
          return await fetchCdnSites(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: {
                userId: values.userId?.trim(),
                userPackageId: values.userPackageId?.trim(),
              },
              orderBy: ['-id'],
            }),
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
    { field: 'id', title: $t('cdn.id'), width: 100 },
    {
      field: 'domains',
      title: $t('site.domains'),
      minWidth: 220,
      slots: { default: 'domains' },
    },
    { field: 'cname', title: 'CNAME', minWidth: 200 },
    { field: 'userId', title: $t('site.userId'), width: 110 },
    { field: 'userPackageId', title: $t('site.package'), width: 110 },
    {
      field: 'status',
      title: $t('site.status'),
      width: 180,
      slots: { default: 'status' },
    },
    {
      field: 'updatedAt',
      title: $t('nodes.updated'),
      formatter: 'formatDateTime',
      width: 170,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 180,
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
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
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="sites-error"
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
      :submit="batchCreateCdnSites"
      @done="grid.reload()"
    />
  </Page>
</template>
