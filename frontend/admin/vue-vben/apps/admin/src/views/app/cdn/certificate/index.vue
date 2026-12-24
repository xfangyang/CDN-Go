<script setup lang="ts">
import type { CertificateBatchItem } from './certificate-batch.vue';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnCertificate, CdnDNSAccount } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { certificateFailureText } from '@cdn/api';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  createCdnCertificate,
  deleteCdnCertificate,
  fetchCdnCertificates,
  fetchDNSAccounts,
  issueCdnCertificate,
  PaginationQuery,
} from '#/api';
import { $t } from '#/locales';
import { ownerColumn, withOwnerNames } from '#/utils/owner-name';
import { fetchOwnerOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import CertificateBatch from './certificate-batch.vue';
import CertificateDrawer from './certificate-drawer.vue';

const error = ref('');
const gridOptions: VxeGridProps<CdnCertificate> = {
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
            await fetchCdnCertificates(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                formValues: { userId: values.userId?.trim() },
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
    { field: 'id', title: $t('cdn.id'), width: 80 },
    { field: 'name', title: $t('site.certificateName'), minWidth: 140 },
    {
      field: 'domains',
      title: $t('site.domains'),
      minWidth: 180,
      formatter: ({ cellValue }) => (cellValue ?? []).join(', '),
    },
    {
      field: 'userId',
      title: $t('site.userId'),
      minWidth: 130,
      formatter: ownerColumn,
    },
    { field: 'issuer', title: $t('site.issuer'), minWidth: 130 },
    {
      field: 'notAfter',
      title: $t('site.notAfter'),
      formatter: 'formatDateTime',
      width: 170,
    },
    {
      field: 'status',
      title: $t('site.status'),
      width: 90,
      slots: { default: 'status' },
    },
    { field: 'siteCount', title: $t('site.siteCount'), width: 80 },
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
      {
        fieldName: 'userId',
        componentProps: { load: fetchOwnerOptions },
        component: 'CdnEntitySelect',
        label: $t('site.userId'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: CertificateDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnCertificate) {
  drawer.setData({ id: row?.id });
  drawer.open();
}
// M6-06 批量申请 through operator DNS accounts or HTTP validation.
const batchOpen = ref(false);
const dnsOptions = ref<{ label: string; value: string }[]>([]);
async function openBatch() {
  batchOpen.value = true;
  try {
    const accounts = await fetchDNSAccounts(new PaginationQuery({}));
    dnsOptions.value = (accounts.items || [])
      .filter((row: CdnDNSAccount) => row.enabled)
      .map((row: CdnDNSAccount) => ({
        label: `${row.name} (${row.provider})`,
        value: `dns_account:${row.id}`,
      }));
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    dnsOptions.value = [];
  }
}
function batchCreate(item: CertificateBatchItem) {
  return createCdnCertificate(item as unknown as CdnCertificate);
}
// M6-06: an ACME certificate that is not queued can be issued again.
const acmeTypes = new Set([
  'CERTIFICATE_TYPE_LETSENCRYPT',
  'CERTIFICATE_TYPE_ZEROSSL',
]);
function reissuable(row: { status?: string; type?: string }) {
  return (
    acmeTypes.has(row.type ?? '') &&
    !['CERTIFICATE_STATUS_ISSUING', 'CERTIFICATE_STATUS_PENDING'].includes(
      row.status ?? '',
    )
  );
}
async function issue(row: CdnCertificate) {
  error.value = '';
  try {
    await issueCdnCertificate(row);
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  }
}
async function remove(row: CdnCertificate) {
  error.value = '';
  try {
    await deleteCdnCertificate(row);
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="certificates-error"
    />
    <Grid
      :table-title="$t('site.certificates')"
      data-testid="certificates-grid"
    >
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:certificate:manage']"
          type="primary"
          data-testid="certificate-create"
          @click="edit()"
        >
          {{ $t('site.addCertificate') }}
        </a-button>
        <a-button
          v-access:code="['cdn:certificate:manage']"
          class="ml-2"
          data-testid="certificate-batch-open"
          @click="openBatch()"
        >
          {{ $t('site.certificateBatch') }}
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag
          :color="
            row.status === 'CERTIFICATE_STATUS_VALID' ? 'green' : 'orange'
          "
        >
          {{ $t(`site.enum.${row.status}`) }}
        </a-tag>
        <div v-if="row.lastError" class="text-xs text-red-500">
          {{ certificateFailureText(row.lastError, $t) }}
        </div>
      </template>
      <template #action="{ row }">
        <!-- 图标按钮和文字按钮按中线对齐。 -->
        <a-space :size="0" align="center">
          <a-button
            v-access:code="['cdn:certificate:manage']"
            type="link"
            :icon="h(LucideFilePenLine)"
            :aria-label="$t('cdn.edit')"
            data-testid="certificate-edit"
            @click="edit(row)"
          />
          <a-button
            v-if="reissuable(row)"
            v-access:code="['cdn:certificate:manage']"
            type="link"
            data-testid="certificate-issue"
            @click="issue(row)"
          >
            {{ $t('site.certificateIssue') }}
          </a-button>
          <a-popconfirm
            :title="$t('site.confirmDeleteCertificate')"
            @confirm="remove(row)"
          >
            <a-button
              v-access:code="['cdn:certificate:manage']"
              type="link"
              danger
              :disabled="(row.siteCount ?? 0) > 0"
              :icon="h(LucideTrash2)"
              :aria-label="$t('cdn.delete')"
              data-testid="certificate-delete"
            />
          </a-popconfirm>
        </a-space>
      </template>
    </Grid>
    <Drawer />
    <CertificateBatch
      v-model:open="batchOpen"
      admin
      :create="batchCreate"
      :dns-options="dnsOptions"
      @done="grid.reload()"
    />
  </Page>
</template>
