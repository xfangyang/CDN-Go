<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type {
  EntitlementPack,
  PackKind,
} from '#/api/composables/package-entitlements';

import { ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchEntitlementPacks,
  useEntitlementPackStatus,
} from '#/api/composables/package-entitlements';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

import CatalogEditor from './catalog-editor.vue';
import {
  formatUpgradeQuantity,
  reportPackError,
  upgradeTypeLabel,
} from './pack-display';
import { formatPackPrice } from './pack-fields';

const { kind } = defineProps<{ kind: PackKind }>();
const { hasAccessByCodes } = useAccess();
const canManage = hasAccessByCodes(['cdn:package:manage']);
const isUpgrade = kind === 'upgradePack';
const actionError = ref('');
const status = useEntitlementPackStatus(kind);
const columns: VxeGridProps<EntitlementPack>['columns'] = [
  { field: 'id', title: $t('cdn.id'), minWidth: 110 },
  { field: 'name', title: $t('cdn.name'), minWidth: 170 },
  ...(isUpgrade
    ? [
        {
          field: 'type',
          title: $t('upgradePack.type'),
          formatter: ({
            cellValue,
          }: {
            cellValue: Parameters<typeof upgradeTypeLabel>[0];
          }) => upgradeTypeLabel(cellValue),
          minWidth: 150,
        },
        {
          field: 'quantity',
          title: $t('upgradePack.quantity'),
          formatter: ({ row }: { row: EntitlementPack }) =>
            formatUpgradeQuantity(row),
          minWidth: 160,
        },
      ]
    : [
        {
          field: 'trafficBytes',
          title: $t('trafficPack.trafficBytes'),
          minWidth: 175,
        },
        {
          field: 'validDays',
          title: $t('trafficPack.validDays'),
          minWidth: 120,
        },
      ]),
  {
    field: 'price',
    title: $t('upgradePack.price'),
    formatter: ({ cellValue }) => formatPackPrice(cellValue),
    minWidth: 160,
  },
  {
    field: 'planIds',
    title: $t('upgradePack.plans'),
    formatter: ({ row }) =>
      row.planIds?.length ? row.planIds.join(', ') : $t('upgradePack.allPlans'),
    minWidth: 160,
  },
  {
    field: 'enabled',
    title: $t('cdn.status'),
    minWidth: 90,
    slots: { default: 'status' },
  },
];
if (canManage) {
  columns.push({
    field: 'action',
    title: $t('cdn.actions'),
    fixed: 'right',
    width: 170,
    showOverflow: false,
    slots: { default: 'action' },
  });
}

const gridOptions: VxeGridProps<EntitlementPack> = {
  columns,
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          return await fetchEntitlementPacks(
            kind,
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: { name: values.name?.trim() },
              orderBy: ['id'],
            }),
          );
        } catch (error) {
          throw new Error(
            reportPackError(error, $t(`${kind}.loadCatalogFailed`)),
          );
        }
      },
    },
  },
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [{ fieldName: 'name', label: $t('cdn.name'), component: 'Input' }],
  },
});
const [Editor, editor] = useVbenDrawer({ connectedComponent: CatalogEditor });

function openEditor(id?: string) {
  actionError.value = '';
  editor.setData({ id });
  editor.open();
}

async function changeStatus(row: EntitlementPack) {
  if (!row.id || !row.revision || status.isPending.value) return;
  actionError.value = '';
  try {
    await status.mutateAsync({
      id: row.id,
      revision: row.revision,
      enabled: !row.enabled,
    });
    notification.success({ message: $t('cdn.saved') });
  } catch (error) {
    actionError.value = reportPackError(error, $t('cdn.failed'));
  }
  await grid.reload();
}
</script>

<template>
  <a-alert
    v-if="actionError"
    class="mb-4"
    type="error"
    :message="actionError"
    :data-testid="`${kind}-status-error`"
  />
  <Grid :data-testid="`${kind}-catalog-grid`">
    <template #toolbar-tools>
      <a-button
        v-if="canManage"
        type="primary"
        :data-testid="`${kind}-create`"
        @click="openEditor()"
      >
        {{ $t(`${kind}.create`) }}
      </a-button>
    </template>
    <template #status="{ row }">
      <a-tag :color="row.enabled ? 'green' : 'default'">
        {{ $t(row.enabled ? 'cdn.active' : 'cdn.disabled') }}
      </a-tag>
    </template>
    <template #action="{ row }">
      <a-space v-if="canManage" :size="0">
        <a-button
          type="link"
          :data-testid="`${kind}-edit`"
          @click="openEditor(row.id)"
        >
          {{ $t('cdn.edit') }}
        </a-button>
        <a-popconfirm
          :title="
            $t(`${kind}.${row.enabled ? 'disableConfirm' : 'enableConfirm'}`)
          "
          :ok-text="$t('ui.button.ok')"
          :cancel-text="$t('ui.button.cancel')"
          @confirm="changeStatus(row)"
        >
          <a-button
            :danger="row.enabled"
            :disabled="status.isPending.value"
            type="link"
            :data-testid="`${kind}-${row.enabled ? 'disable' : 'enable'}`"
          >
            {{ $t(row.enabled ? 'cdn.disable' : 'cdn.enable') }}
          </a-button>
        </a-popconfirm>
      </a-space>
    </template>
  </Grid>
  <Editor v-if="canManage" :kind="kind" @saved="grid.reload()" />
</template>
