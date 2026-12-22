<script setup lang="ts">
import type { CdnDNSRecordState } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { dnsStateName, fetchDNSRecords, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueColumn } from '#/utils/value-label';

import OwnershipDrawer from '../ownership-drawer.vue';

const error = ref('');
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    height: 'auto',
    rowConfig: { keyField: 'id' },
    pagerConfig: {},
    toolbarConfig: { refresh: true },
    columns: [
      { field: 'id', title: $t('cdn.id'), width: 90 },
      { field: 'fqdn', title: $t('dns.fqdn'), minWidth: 240 },
      { field: 'provider', title: $t('dns.provider'), minWidth: 110 },
      {
        field: 'kind',
        title: $t('dns.kind'),
        formatter: valueColumn('dnsKind'),
        minWidth: 120,
      },
      {
        field: 'operation',
        title: $t('dns.operation'),
        formatter: valueColumn('dnsOperation'),
        width: 90,
      },
      { field: 'desiredGeneration', title: $t('dns.desired'), width: 100 },
      { field: 'writtenGeneration', title: $t('dns.written'), width: 100 },
      { field: 'readbackGeneration', title: $t('dns.readback'), width: 100 },
      {
        field: 'state',
        title: $t('dns.status'),
        slots: { default: 'state' },
        minWidth: 170,
      },
      {
        field: 'taskStatus',
        title: $t('dns.task'),
        formatter: valueColumn('status'),
        minWidth: 120,
      },
      { field: 'lastError', title: $t('dns.lastError'), minWidth: 190 },
      {
        field: 'updatedAt',
        title: $t('nodes.updated'),
        formatter: 'formatDateTime',
        width: 180,
      },
      {
        field: 'action',
        title: $t('cdn.actions'),
        slots: { default: 'action' },
        fixed: 'right',
        width: 230,
      },
    ],
    proxyConfig: {
      ajax: {
        query: async (
          { page }: { page: { currentPage: number; pageSize: number } },
          values: Record<string, unknown>,
        ) => {
          error.value = '';
          try {
            return await fetchDNSRecords(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                formValues: values,
                orderBy: ['-id'],
              }),
            );
          } catch (error_) {
            console.error(safeCdnRequestError(error_));
            error.value = $t('dns.failed');
            throw error_;
          }
        },
      },
    },
  },
  formOptions: {
    schema: [{ fieldName: 'fqdn', component: 'Input', label: $t('dns.fqdn') }],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: OwnershipDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function recover(row: CdnDNSRecordState) {
  drawer.setData({ row });
  drawer.open();
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="dns-records-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('dns.records')" data-testid="dns-records-grid">
      <template #state="{ row }">
        <a-tag>{{ $t(`dns.${dnsStateName(row)}`) }}</a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          v-if="
            row.intentGeneration &&
            row.intentGeneration !== '0' &&
            row.intentOperation === 'UPSERT' &&
            !row.providerRecordId
          "
          v-access:code="['cdn:dns:manage']"
          type="link"
          data-testid="dns-ownership-open"
          @click="recover(row)"
        >
          {{ $t('dns.ownership') }}
        </a-button>
      </template>
    </Grid>

    <Drawer />
  </Page>
</template>
