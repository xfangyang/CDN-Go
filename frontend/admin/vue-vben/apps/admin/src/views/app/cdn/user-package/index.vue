<script setup lang="ts">
import type { SoldPackageMode } from './display';

import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnAdminUserPackage } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchUserPackages, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { ownerColumn, withOwnerNames } from '#/utils/owner-name';
import { fetchPlanOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import AssignDrawer from './assign-drawer.vue';
import DeletionDrawer from './deletion-drawer.vue';
import { packageDNSStatus, packageStatus } from './display';
import PackageDrawer from './package-drawer.vue';

type Row = { id: string } & CdnAdminUserPackage;
const queryError = ref('');
const gridOptions: VxeGridProps<Row> = {
  height: 'auto',
  pagerConfig: {},
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        queryError.value = '';
        try {
          const result = await fetchUserPackages(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: {
                userId: values.userId,
                planId: values.planId?.trim(),
                cnameFqdn: values.cnameFqdn?.trim(),
              },
              orderBy: ['id'],
            }),
          );
          return await withOwnerNames({
            ...result,
            items: result.items?.flatMap((item) =>
              item.package?.id ? [{ ...item, id: item.package.id }] : [],
            ),
          });
        } catch (error) {
          console.error(safeCdnRequestError(error));
          queryError.value = $t('packages.loadFailed');
          throw error;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), minWidth: 140 },
    { field: 'package.name', title: $t('cdn.name'), minWidth: 160 },
    {
      field: 'userId',
      title: $t('packages.customer'),
      minWidth: 130,
      formatter: ownerColumn,
    },
    { field: 'package.cnameFqdn', title: 'CNAME', minWidth: 220 },
    {
      field: 'package.expiresAt',
      title: $t('soldPackages.expiresAt'),
      formatter: 'formatDateTime',
      minWidth: 180,
    },
    {
      field: 'package.status',
      title: $t('cdn.status'),
      slots: { default: 'status' },
      minWidth: 95,
    },
    {
      field: 'package.dnsStatus',
      title: $t('soldPackages.dnsStatus'),
      slots: { default: 'dns' },
      minWidth: 155,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 280,
      showOverflow: false,
      slots: { default: 'action' },
    },
  ],
};

const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        component: 'CdnCustomerSelect',
        fieldName: 'userId',
        label: $t('packages.customer'),
      },
      {
        component: 'CdnEntitySelect',
        fieldName: 'planId',
        label: $t('soldPackages.planId'),
        componentProps: {
          load: fetchPlanOptions,
          'data-testid': 'sold-package-plan-filter',
        },
      },
      { component: 'Input', fieldName: 'cnameFqdn', label: 'CNAME' },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: PackageDrawer,
});
const [Assign, assign] = useVbenDrawer({
  connectedComponent: AssignDrawer,
});
const [Deletion, deletion] = useVbenDrawer({
  connectedComponent: DeletionDrawer,
});

function open(row: Row, mode: SoldPackageMode) {
  drawer.setData({ id: row.id, mode });
  drawer.open();
}

function adminDisabled(row: Row) {
  return row.package?.disableReasons?.includes(
    'USER_PACKAGE_DISABLE_REASON_ADMIN',
  );
}

function openDeletion(row: Row) {
  deletion.setData({ id: row.id });
  deletion.open();
}
</script>

<template>
  <Page auto-content-height>
    <a-alert
      v-if="queryError"
      class="mb-4"
      type="error"
      :message="queryError"
      data-testid="sold-package-load-error"
    >
      <template #action>
        <a-button @click="grid.reload()">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <Grid
      :table-title="$t('soldPackages.title')"
      data-testid="sold-package-grid"
    >
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:user-package:manage']"
          data-testid="package-assign-open"
          type="primary"
          @click="assign.open()"
        >
          {{ $t('package-purchase.assign') }}
        </a-button>
      </template>
      <template #status="{ row }">
        <a-tag
          :color="
            row.package?.status === 'USER_PACKAGE_STATUS_ACTIVE'
              ? 'green'
              : 'default'
          "
        >
          {{ packageStatus(row.package?.status) }}
        </a-tag>
      </template>
      <template #dns="{ row }">
        {{ packageDNSStatus(row.package?.dnsStatus) }}
      </template>
      <template #action="{ row }">
        <a-space :size="0" wrap>
          <a-button
            type="link"
            data-testid="sold-package-detail"
            @click="open(row, 'detail')"
          >
            {{ $t('soldPackages.detail') }}
          </a-button>
          <a-button
            v-if="adminDisabled(row)"
            v-access:code="['cdn:user-package:manage']"
            type="link"
            data-testid="sold-package-enable"
            @click="open(row, 'enable')"
          >
            {{ $t('cdn.enable') }}
          </a-button>
          <a-button
            v-else
            v-access:code="['cdn:user-package:manage']"
            :disabled="row.package?.status === 'USER_PACKAGE_STATUS_DELETED'"
            danger
            type="link"
            data-testid="sold-package-disable"
            @click="open(row, 'disable')"
          >
            {{ $t('cdn.disable') }}
          </a-button>
          <a-button
            v-access:code="['cdn:user-package:manage']"
            :disabled="row.package?.status === 'USER_PACKAGE_STATUS_DELETED'"
            type="link"
            data-testid="sold-package-sync"
            @click="open(row, 'sync')"
          >
            {{ $t('soldPackages.sync') }}
          </a-button>
          <a-button
            v-if="row.package?.status !== 'USER_PACKAGE_STATUS_DELETED'"
            v-access:code="['cdn:user-package:manage']"
            data-testid="sold-package-delete-open"
            danger
            type="link"
            @click="openDeletion(row)"
          >
            {{ $t('cdn.delete') }}
          </a-button>
        </a-space>
      </template>
    </Grid>
    <Drawer @saved="grid.reload()" />
    <Assign @saved="grid.reload()" />
    <Deletion @saved="grid.reload()" />
  </Page>
</template>
