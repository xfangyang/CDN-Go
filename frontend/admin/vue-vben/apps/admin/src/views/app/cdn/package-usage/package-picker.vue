<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnAdminUserPackage } from '#/api';

import { ref } from 'vue';

import { useAccess } from '@vben/access';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchUserPackages, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { ownerColumn, withOwnerNames } from '#/utils/owner-name';
import { safeCdnRequestError } from '#/utils/request-error';

const props = defineProps<{
  action: string;
  testId: string;
  title: string;
}>();
const emit = defineEmits<{ select: [item: { id: string; name: string }] }>();
const error = ref(false);
const { hasAccessByCodes } = useAccess();
const schema: VbenFormSchema[] = [
  {
    component: 'Input',
    componentProps: { 'data-testid': `${props.testId}-name` },
    fieldName: 'name',
    label: $t('packageUsage.packageName'),
  },
  {
    component: 'Input',
    componentProps: { inputmode: 'numeric' },
    fieldName: 'id',
    label: $t('packageUsage.packageId'),
  },
];
if (hasAccessByCodes(['cdn:customer:view'])) {
  schema.push({
    component: 'CdnCustomerSelect',
    fieldName: 'userId',
    label: $t('packageUsage.owner'),
  });
}

type Row = { id: string } & CdnAdminUserPackage;
const gridOptions: VxeGridProps<Row> = {
  columns: [
    { field: 'id', minWidth: 100, title: $t('packageUsage.packageId') },
    {
      field: 'package.name',
      minWidth: 160,
      title: $t('packageUsage.packageName'),
    },
    {
      field: 'userId',
      minWidth: 130,
      title: $t('packageUsage.owner'),
      formatter: ownerColumn,
    },
    { field: 'package.cnameFqdn', minWidth: 210, title: 'CNAME' },
    {
      field: 'action',
      fixed: 'right',
      showOverflow: false,
      slots: { default: 'action' },
      title: $t('cdn.actions'),
      width: 120,
    },
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        error.value = false;
        try {
          const result = await fetchUserPackages(
            new PaginationQuery({
              formValues: {
                id: values.id?.trim(),
                name: values.name?.trim(),
                userId: values.userId,
              },
              orderBy: ['-id'],
              paging: { page: page.currentPage, pageSize: page.pageSize },
            }),
          );
          return await withOwnerNames({
            ...result,
            items: result.items?.flatMap((item) =>
              item.package?.id ? [{ ...item, id: item.package.id }] : [],
            ),
          });
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = true;
          throw error_;
        }
      },
    },
  },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
};
const [Grid, grid] = useVbenVxeGrid({ formOptions: { schema }, gridOptions });
</script>

<template>
  <a-alert
    v-if="error"
    class="mb-3"
    :data-testid="`${testId}-error`"
    :message="$t('packageUsage.loadFailed')"
    type="error"
  >
    <template #action>
      <a-button @click="grid.reload()">{{ $t('packageUsage.retry') }}</a-button>
    </template>
  </a-alert>
  <Grid :data-testid="testId" :table-title="title">
    <template #action="{ row }">
      <a-button
        :data-testid="`${testId}-open-${row.id}`"
        type="link"
        @click="emit('select', { id: row.id, name: row.package?.name ?? '' })"
      >
        {{ action }}
      </a-button>
    </template>
  </Grid>
</template>
