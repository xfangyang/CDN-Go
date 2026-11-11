<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type {
  MarketingCategory,
  MarketingEntry,
  MarketingKind,
} from '#/api/composables/marketing';

import { ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchMarketingCatalog,
  useMarketingStatus,
} from '#/api/composables/marketing';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

import { formatPackPrice } from '../pack-entitlements/pack-fields';
import {
  categoryName,
  formatDiscount,
  formatLimit,
  reportMarketingError,
} from './marketing-display';
import MarketingEditor from './marketing-editor.vue';
import { anyPeriod, supportsBillingPeriod } from './marketing-fields';

const { kind } = defineProps<{ kind: MarketingKind }>();
const { hasAccessByCodes } = useAccess();
const canManage = hasAccessByCodes(['cdn:package:manage']);
const isRule = kind === 'rules';
const nameField = isRule ? 'name' : 'code';
const nameLabel = $t(isRule ? 'cdn.name' : 'marketing.code');
const status = useMarketingStatus(kind);
const actionError = ref('');

type Columns = NonNullable<VxeGridProps<MarketingEntry>['columns']>;
const ruleColumns: Columns = [
  {
    field: 'category',
    title: $t('marketing.category'),
    formatter: ({ cellValue }) => categoryName(cellValue),
    minWidth: 115,
  },
  {
    field: 'userGroupIds',
    title: $t('marketing.userGroups'),
    formatter: ({ cellValue }) =>
      cellValue?.length ? cellValue.join(', ') : $t('marketing.allUserGroups'),
    minWidth: 155,
  },
  {
    field: 'duration',
    title: $t('marketing.duration'),
    formatter: ({ row }) =>
      'category' in row && supportsBillingPeriod(row.category)
        ? $t(`marketing.periods.${row.duration ?? anyPeriod}`)
        : '',
    minWidth: 110,
  },
  {
    field: 'priority',
    title: $t('marketing.priority'),
    formatter: ({ cellValue }) => cellValue ?? 0,
    minWidth: 95,
  },
];
const couponColumns: Columns = [
  {
    field: 'categories',
    title: $t('marketing.category'),
    formatter: ({ cellValue }) =>
      cellValue?.length
        ? (cellValue as MarketingCategory[])
            .map((category) => categoryName(category))
            .join(', ')
        : $t('marketing.allCategories'),
    minWidth: 155,
  },
  {
    field: 'planIds',
    title: $t('marketing.plans'),
    formatter: ({ cellValue }) =>
      cellValue?.length ? cellValue.join(', ') : $t('marketing.allPlans'),
    minWidth: 145,
  },
  {
    field: 'minAmount',
    title: $t('marketing.minAmount'),
    formatter: ({ cellValue }) => formatPackPrice(cellValue ?? '0'),
    minWidth: 155,
  },
  {
    field: 'totalLimit',
    title: $t('marketing.totalLimit'),
    formatter: ({ cellValue }) => formatLimit(cellValue),
    minWidth: 155,
  },
  {
    field: 'perUserLimit',
    title: $t('marketing.perUserLimit'),
    formatter: ({ cellValue }) => formatLimit(cellValue),
    minWidth: 130,
  },
];
const columns: Columns = [
  { field: 'id', title: $t('cdn.id'), minWidth: 100 },
  { field: nameField, title: nameLabel, minWidth: 180 },
  {
    field: 'discountValue',
    title: $t('marketing.discount'),
    formatter: ({ row }) => formatDiscount(row),
    minWidth: 165,
  },
  ...(isRule ? ruleColumns : couponColumns),
  {
    field: 'startsAt',
    title: $t('marketing.startsAt'),
    formatter: 'formatDateTime',
    minWidth: 180,
  },
  {
    field: 'endsAt',
    title: $t('marketing.endsAt'),
    formatter: 'formatDateTime',
    minWidth: 180,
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
const gridOptions: VxeGridProps<MarketingEntry> = {
  columns,
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          return await fetchMarketingCatalog(
            kind,
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: isRule
                ? { name: values.name?.trim() }
                : { code__icontains: values.code?.trim() },
              orderBy: ['id'],
            }),
          );
        } catch (error) {
          throw new Error(
            reportMarketingError(error, $t(`marketing.${kind}.loadFailed`)),
          );
        }
      },
    },
  },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [{ component: 'Input', fieldName: nameField, label: nameLabel }],
  },
});
const [Editor, editor] = useVbenDrawer({ connectedComponent: MarketingEditor });

function openEditor(id?: string) {
  actionError.value = '';
  editor.setData({ id });
  editor.open();
}

async function changeStatus(row: MarketingEntry) {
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
    actionError.value = reportMarketingError(error, $t('cdn.failed'));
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
    :data-testid="`marketing-${kind}-status-error`"
  />
  <Grid :data-testid="`marketing-${kind}-grid`">
    <template #toolbar-tools>
      <a-button
        v-if="canManage"
        type="primary"
        :data-testid="`marketing-${kind}-create`"
        @click="openEditor()"
      >
        {{ $t(`marketing.${kind}.create`) }}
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
          :data-testid="`marketing-${kind}-edit`"
          @click="openEditor(row.id)"
        >
          {{ $t('cdn.edit') }}
        </a-button>
        <a-popconfirm
          :title="
            $t(
              `marketing.${kind}.${row.enabled ? 'disableConfirm' : 'enableConfirm'}`,
            )
          "
          :ok-text="$t('ui.button.ok')"
          :cancel-text="$t('ui.button.cancel')"
          @confirm="changeStatus(row)"
        >
          <a-button
            :danger="row.enabled"
            :disabled="status.isPending.value"
            type="link"
            :data-testid="`marketing-${kind}-${row.enabled ? 'disable' : 'enable'}`"
          >
            {{ $t(row.enabled ? 'cdn.disable' : 'cdn.enable') }}
          </a-button>
        </a-popconfirm>
      </a-space>
    </template>
  </Grid>
  <Editor v-if="canManage" :kind="kind" @saved="grid.reload()" />
</template>
