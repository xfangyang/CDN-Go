<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnCouponUsage } from '#/api/composables/marketing';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchCouponUsages } from '#/api/composables/marketing';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

import { reportMarketingError } from './marketing-display';

const idFilters = ['couponId', 'userId', 'orderId'] as const;
const gridOptions: VxeGridProps<CdnCouponUsage> = {
  columns: [
    { field: 'id', title: $t('cdn.id'), minWidth: 105 },
    { field: 'code', title: $t('marketing.code'), minWidth: 155 },
    ...idFilters.map((field) => ({
      field,
      title: $t(`marketing.${field}`),
      minWidth: 140,
    })),
    {
      field: 'createdAt',
      title: $t('marketing.usedAt'),
      formatter: 'formatDateTime',
      minWidth: 185,
    },
  ],
  height: 'auto',
  pagerConfig: { pageSizes: [10, 20, 50, 100] },
  proxyConfig: {
    ajax: {
      async query({ page }, values) {
        try {
          return await fetchCouponUsages(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: {
                couponId: values.couponId?.trim(),
                userId: values.userId?.trim(),
                orderId: values.orderId?.trim(),
              },
              orderBy: ['-created_at', '-id'],
            }),
          );
        } catch (error) {
          throw new Error(
            reportMarketingError(error, $t('marketing.loadUsagesFailed')),
          );
        }
      },
    },
  },
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
};
const [Grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: idFilters.map((field) => ({
      component: 'Input',
      fieldName: field,
      label: $t(`marketing.${field}`),
      componentProps: { inputmode: 'numeric' },
    })),
  },
});
</script>

<template>
  <Grid data-testid="marketing-usages-grid" />
</template>
