<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnDNSAccount, CdnRootDomain } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchDNSAccounts,
  fetchRootDomains,
  PaginationQuery,
  useDeleteDNSAccount,
  useDeleteRootDomain,
  useTestDNSConnection,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import ResourceDrawer from './resource-drawer.vue';

const props = defineProps<{ kind: 'account' | 'root' }>();
type Row = Partial<CdnDNSAccount & CdnRootDomain>;
const error = ref('');
const removeAccount = useDeleteDNSAccount();
const removeRoot = useDeleteRootDomain();
const check = useTestDNSConnection();
// 根域名只带账号编号，列表里换成账号名称 / roots carry the account id only.
const accountNames = new Map<string, string>();
async function loadAccountNames() {
  try {
    const result = await fetchDNSAccounts(new PaginationQuery({}));
    for (const row of result.items ?? []) {
      if (row.id && row.name) accountNames.set(row.id, row.name);
    }
  } catch (error_) {
    // 名称只用于显示，取不到时仍显示编号，不挡住列表。
    console.error(safeCdnRequestError(error_));
  }
}
const columns: VxeGridProps<Row>['columns'] = [
  { field: 'id', title: $t('cdn.id'), minWidth: 100 },
  ...(props.kind === 'account'
    ? [
        { field: 'name', title: $t('cdn.name'), minWidth: 170 },
        { field: 'provider', title: $t('dns.provider'), minWidth: 160 },
        { field: 'ttl', title: $t('dns.ttl'), width: 100 },
        {
          field: 'credentialsSet',
          title: $t('dns.credentials'),
          slots: { default: 'credentials' },
        },
      ]
    : [
        { field: 'domain', title: $t('dns.domain'), minWidth: 210 },
        {
          field: 'dnsAccountId',
          title: $t('dns.account'),
          formatter: ({ cellValue }: { cellValue: string }) =>
            accountNames.get(cellValue) ?? cellValue,
          minWidth: 120,
        },
        { field: 'zoneId', title: $t('dns.zone'), minWidth: 150 },
      ]),
  {
    field: 'enabled',
    title: $t('nodes.enabled'),
    slots: { default: 'enabled' },
    width: 90,
  },
  { field: 'remark', title: $t('dns.remark'), minWidth: 120 },
  {
    field: 'updatedAt',
    title: $t('nodes.updated'),
    formatter: 'formatDateTime',
    width: 180,
  },
  {
    field: 'action',
    title: $t('cdn.actions'),
    fixed: 'right',
    width: props.kind === 'account' ? 235 : 100,
    slots: { default: 'action' },
  },
];
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    height: 'auto',
    rowConfig: { keyField: 'id' },
    pagerConfig: {},
    toolbarConfig: { refresh: true },
    columns,
    proxyConfig: {
      ajax: {
        query: async (
          { page }: { page: { currentPage: number; pageSize: number } },
          values: Record<string, unknown>,
        ) => {
          error.value = '';
          try {
            const query = new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['-id'],
            });
            if (props.kind === 'account') {
              return await fetchDNSAccounts(query);
            }
            await loadAccountNames();
            return await fetchRootDomains(query);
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
    schema: [
      {
        fieldName: props.kind === 'account' ? 'name' : 'domain',
        component: 'Input',
        label: $t(props.kind === 'account' ? 'cdn.name' : 'dns.domain'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: ResourceDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: Row) {
  drawer.setData({ kind: props.kind, row });
  drawer.open();
}
async function remove(row: Row) {
  if (!row.id) return;
  try {
    await (props.kind === 'account'
      ? removeAccount.mutateAsync(row.id)
      : removeRoot.mutateAsync(row.id));
    notification.success({ message: $t('dns.deleted') });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('dns.failed');
  }
}
async function test(row: Row) {
  if (!row.id) return;
  try {
    await check.mutateAsync(row.id);
    notification.success({ message: $t('dns.testOK') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('dns.failed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      :data-testid="`dns-${kind}-error`"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid
      :table-title="$t(kind === 'account' ? 'dns.accounts' : 'dns.roots')"
      :data-testid="`dns-${kind}-grid`"
    >
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:dns:manage']"
          type="primary"
          :data-testid="`dns-${kind}-create`"
          @click="edit()"
        >
          {{ $t(kind === 'account' ? 'dns.createAccount' : 'dns.createRoot') }}
        </a-button>
      </template>
      <template #credentials="{ row }">
        <a-tag>
          {{ row.credentialsSet ? $t('dns.credentialsSet') : '—' }}
        </a-tag>
      </template>
      <template #enabled="{ row }">
        <a-tag>
          {{ row.enabled ? $t('nodes.yes') : $t('nodes.no') }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          v-if="kind === 'account'"
          v-access:code="['cdn:dns:manage']"
          type="link"
          data-testid="dns-test-connection"
          :loading="check.isPending.value"
          @click="test(row)"
        >
          {{ $t('dns.test') }}
        </a-button>
        <a-button
          v-access:code="['cdn:dns:manage']"
          type="link"
          :icon="h(LucideFilePenLine)"
          :aria-label="$t('cdn.edit')"
          :data-testid="`dns-${kind}-edit`"
          @click="edit(row)"
        />
        <a-popconfirm :title="$t('cdn.confirmDelete')" @confirm="remove(row)">
          <a-button
            v-access:code="['cdn:dns:manage']"
            type="link"
            danger
            :icon="h(LucideTrash2)"
            :aria-label="$t('cdn.delete')"
            :data-testid="`dns-${kind}-delete`"
          />
        </a-popconfirm>
      </template>
    </Grid>

    <Drawer />
  </Page>
</template>
