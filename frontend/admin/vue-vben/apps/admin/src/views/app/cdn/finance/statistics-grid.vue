<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type {
  CdnRechargeStatistics,
  CdnRechargeStatisticsBucket,
} from '#/api/composables/finance';

import { shallowRef } from 'vue';

import { dateUtil } from '@vben/utils';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchRechargeStatistics } from '#/api/composables/finance';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';

import {
  displayFinanceAmount,
  financeLabel,
  isStatisticsZoneError,
  reportFinanceError,
} from './display';
import {
  formatStatisticsDate,
  rechargeStatisticsRequest,
  statisticsIntervals,
} from './finance-fields';

const { timeZone } = defineProps<{ timeZone: string }>();
const emit = defineEmits<{ zoneInvalidated: [message: string] }>();
const summary = shallowRef<CdnRechargeStatistics>();
const today = dateUtil().tz(timeZone).startOf('day');
const startDate = today.subtract(6, 'day').format('YYYY-MM-DD');
const endDate = today.add(1, 'day').format('YYYY-MM-DD');
const interval = statisticsIntervals[0];
let requestGeneration = 0;
const gridOptions: VxeGridProps<CdnRechargeStatisticsBucket> = {
  columns: [
    {
      field: 'startAt',
      formatter: ({ cellValue }) =>
        cellValue ? formatStatisticsDate(cellValue, timeZone) : '',
      minWidth: 180,
      title: $t('finance.bucketStart'),
    },
    {
      align: 'right',
      field: 'approvedCount',
      minWidth: 140,
      title: $t('finance.approvedCount'),
    },
    {
      align: 'right',
      field: 'amount',
      formatter: ({ cellValue }) => displayFinanceAmount(cellValue),
      minWidth: 180,
      title: $t('finance.creditedAmount'),
    },
  ],
  height: 'auto',
  pagerConfig: { enabled: false },
  proxyConfig: {
    ajax: {
      async query(_, values) {
        const generation = ++requestGeneration;
        summary.value = undefined;
        try {
          const result = await fetchRechargeStatistics(
            rechargeStatisticsRequest({
              endDate: values.endDate ?? endDate,
              interval: values.interval ?? interval,
              startDate: values.startDate ?? startDate,
              timeZone,
              userId: values.userId,
            }),
          );
          if (generation === requestGeneration) summary.value = result;
          return result;
        } catch (error) {
          const message = reportFinanceError(error, 'finance.loadFailed');
          if (
            generation === requestGeneration &&
            isStatisticsZoneError(error)
          ) {
            emit('zoneInvalidated', message);
          }
          throw new Error(message);
        }
      },
    },
  },
  rowConfig: { keyField: 'startAt' },
  toolbarConfig: { refresh: true },
};
const [Grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        component: 'DatePicker',
        componentProps: { allowClear: false, valueFormat: 'YYYY-MM-DD' },
        defaultValue: startDate,
        fieldName: 'startDate',
        label: $t('finance.startDate'),
        rules: 'required',
      },
      {
        component: 'DatePicker',
        componentProps: { allowClear: false, valueFormat: 'YYYY-MM-DD' },
        defaultValue: endDate,
        fieldName: 'endDate',
        label: $t('finance.stopDate'),
        rules: 'required',
      },
      {
        component: 'Select',
        componentProps: {
          options: statisticsIntervals.map((value) => ({
            label: financeLabel(value),
            value,
          })),
        },
        defaultValue: interval,
        fieldName: 'interval',
        label: $t('finance.interval'),
        rules: 'selectRequired',
      },
      {
        component: 'CdnEntitySelect',
        componentProps: {
          load: fetchOwnerOptions,
          'data-testid': 'finance-statistics-user',
        },
        fieldName: 'userId',
        label: $t('finance.customer'),
      },
    ],
  },
});
</script>

<template>
  <Grid data-testid="finance-statistics-grid">
    <template #top>
      <a-descriptions
        v-if="summary"
        class="mb-3"
        size="small"
        bordered
        :column="{ xs: 1, md: 2 }"
        data-testid="finance-statistics-summary"
      >
        <a-descriptions-item :label="$t('finance.approvedCount')">
          {{ summary.approvedCount ?? '0' }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.creditedAmount')">
          {{ displayFinanceAmount(summary.amount) }} {{ summary.currency }}
        </a-descriptions-item>
      </a-descriptions>
    </template>
  </Grid>
</template>
