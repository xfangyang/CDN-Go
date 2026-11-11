<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnFinanceWallet } from '#/api/composables/finance';

import { ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchFinanceWallets,
  useSaveFinanceWallet,
} from '#/api/composables/finance';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

import { reportFinanceError } from './display';
import WalletDrawer from './wallet-drawer.vue';

const { hasAccessByCodes } = useAccess();
const canManage = hasAccessByCodes(['cdn:finance:manage']);
const error = ref('');
const status = useSaveFinanceWallet();
const gridOptions: VxeGridProps<CdnFinanceWallet> = {
  columns: [
    { field: 'name', minWidth: 160, title: $t('cdn.name') },
    { field: 'currency', minWidth: 80, title: $t('finance.currency') },
    { field: 'network', minWidth: 90, title: $t('finance.network') },
    { field: 'address', minWidth: 320, title: $t('finance.address') },
    {
      field: 'enabled',
      minWidth: 100,
      slots: { default: 'enabled' },
      title: $t('cdn.status'),
    },
    ...(canManage
      ? [
          {
            field: 'action',
            fixed: 'right' as const,
            showOverflow: false,
            slots: { default: 'action' },
            title: $t('cdn.actions'),
            width: 185,
          },
        ]
      : []),
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          return await fetchFinanceWallets(
            new PaginationQuery({
              formValues: { name: values.name?.trim() },
              orderBy: ['id'],
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          );
        } catch (error_) {
          throw new Error(reportFinanceError(error_, 'finance.loadFailed'));
        }
      },
    },
  },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
};

const [Grid, grid] = useVbenVxeGrid({
  formOptions: {
    schema: [{ component: 'Input', fieldName: 'name', label: $t('cdn.name') }],
  },
  gridOptions,
});
const [Drawer, drawer] = useVbenDrawer({ connectedComponent: WalletDrawer });

function open(id?: string) {
  error.value = '';
  drawer.setData({ id });
  drawer.open();
}

async function toggle(row: CdnFinanceWallet) {
  if (!row.id || !row.revision || status.isPending.value) return;
  error.value = '';
  try {
    await status.mutateAsync({
      data: { enabled: !row.enabled },
      id: row.id,
      revision: row.revision,
    });
    notification.success({ message: $t('finance.saved') });
  } catch (error_) {
    error.value = reportFinanceError(error_, 'finance.saveFailed');
  }
  await grid.reload();
}
</script>

<template>
  <a-alert v-if="error" class="mb-4" :message="error" type="error" />
  <Grid data-testid="finance-wallet-grid">
    <template #toolbar-tools>
      <a-button
        v-if="canManage"
        data-testid="finance-wallet-create"
        type="primary"
        @click="open()"
      >
        {{ $t('finance.createWallet') }}
      </a-button>
    </template>
    <template #enabled="{ row }">
      <a-tag :color="row.enabled ? 'green' : 'default'">
        {{ $t(row.enabled ? 'finance.enabled' : 'cdn.disabled') }}
      </a-tag>
    </template>
    <template #action="{ row }">
      <a-space v-if="canManage" :size="0">
        <a-button
          data-testid="finance-wallet-edit"
          type="link"
          @click="open(row.id)"
        >
          {{ $t('cdn.edit') }}
        </a-button>
        <a-popconfirm
          :title="
            $t(
              row.enabled
                ? 'finance.disableWalletConfirm'
                : 'finance.enableWalletConfirm',
            )
          "
          :ok-text="$t('ui.button.ok')"
          :cancel-text="$t('ui.button.cancel')"
          @confirm="toggle(row)"
        >
          <a-button
            :danger="row.enabled"
            :data-testid="
              row.enabled ? 'finance-wallet-disable' : 'finance-wallet-enable'
            "
            :disabled="status.isPending.value"
            type="link"
          >
            {{ $t(row.enabled ? 'cdn.disable' : 'cdn.enable') }}
          </a-button>
        </a-popconfirm>
      </a-space>
    </template>
  </Grid>
  <Drawer v-if="canManage" @saved="grid.reload()" />
</template>
