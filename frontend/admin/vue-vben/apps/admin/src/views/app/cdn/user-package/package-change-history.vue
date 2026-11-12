<script setup lang="ts">
import { computed, ref, toRef } from 'vue';

import { dateUtil } from '@vben/utils';

import { formatPackageChangeAmount, packageChangeLabel } from '@cdn/api';

import {
  usePackageChangeRecords,
  usePackageChangeTerms,
} from '#/api/composables/package-change';
import { useAdminPackageUsageTimeZone } from '#/api/composables/package-usage';
import { $t } from '#/locales';

const props = defineProps<{ id: string }>();
const id = toRef(props, 'id');
const termPage = ref(1);
const changePage = ref(1);
const pageSize = 10;
const terms = usePackageChangeTerms(id, termPage, pageSize);
const changes = usePackageChangeRecords(id, changePage, pageSize);
const zone = useAdminPackageUsageTimeZone(id);
const dateError = zone.isError;
const retryDates = zone.refetch;
function formatDate(value?: string) {
  return value && zone.data.value
    ? dateUtil.utc(value).tz(zone.data.value).format('YYYY-MM-DD HH:mm:ss')
    : '—';
}

const termColumns = [
  { dataIndex: 'id', title: $t('packageChange.recordId') },
  { dataIndex: 'orderId', title: $t('packageChange.orderId') },
  { dataIndex: 'source', title: $t('packageChange.sourceLabel') },
  { dataIndex: 'startsAt', title: $t('packageChange.startsAt') },
  { dataIndex: 'endsAt', title: $t('packageChange.endsAt') },
  { dataIndex: 'closedAt', title: $t('packageChange.closedAt') },
  { dataIndex: 'amount', title: $t('packageChange.amount') },
];
const changeColumns = [
  { dataIndex: 'orderId', title: $t('packageChange.orderId') },
  { dataIndex: 'plans', title: $t('packageChange.plans') },
  { dataIndex: 'mode', title: $t('packageChange.modeLabel') },
  { dataIndex: 'status', title: $t('packageChange.statusLabel') },
  { dataIndex: 'createdAt', title: $t('packageChange.createdAt') },
  { dataIndex: 'remainingValue', title: $t('packageChange.remainingValue') },
  { dataIndex: 'newCost', title: $t('packageChange.newCost') },
  { dataIndex: 'chargedAmount', title: $t('packageChange.resultCharged') },
  { dataIndex: 'refundedAmount', title: $t('packageChange.resultRefunded') },
];
const sections = computed(() => [
  {
    columns: termColumns,
    empty: 'packageChange.noTerms',
    key: 'terms',
    page: termPage.value,
    query: terms,
    title: 'packageChange.terms',
    width: 900,
  },
  {
    columns: changeColumns,
    empty: 'packageChange.noChanges',
    key: 'changes',
    page: changePage.value,
    query: changes,
    title: 'packageChange.changes',
    width: 1080,
  },
]);
const dateColumns = new Set(['closedAt', 'createdAt', 'endsAt', 'startsAt']);
const moneyColumns = new Set([
  'amount',
  'chargedAmount',
  'newCost',
  'refundedAmount',
  'remainingValue',
]);

function goTo(section: string, current: number | undefined) {
  const page = section === 'terms' ? termPage : changePage;
  page.value = current ?? 1;
}
</script>

<template>
  <div class="my-4 space-y-4">
    <a-alert
      v-if="dateError"
      :message="$t('packageChange.timezoneFailed')"
      type="warning"
    >
      <template #action>
        <a-button @click="retryDates()">
          {{ $t('packageChange.retry') }}
        </a-button>
      </template>
    </a-alert>
    <a-card
      v-for="section in sections"
      :key="section.key"
      :title="$t(section.title)"
      size="small"
    >
      <template #extra>
        <a-button
          :loading="section.query.isFetching.value"
          @click="section.query.refetch()"
        >
          {{ $t('packageChange.refresh') }}
        </a-button>
      </template>
      <a-alert
        v-if="section.query.isPending.value"
        :message="$t('packageChange.loading')"
        type="info"
      />
      <a-alert
        v-else-if="section.query.isError.value"
        :message="$t('packageChange.loadFailed')"
        type="error"
      >
        <template #action>
          <a-button @click="section.query.refetch()">
            {{ $t('packageChange.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-table
        v-else
        :columns="section.columns"
        :data-source="section.query.data.value?.items ?? []"
        :data-testid="`admin-package-change-${section.key}`"
        :loading="section.query.isFetching.value"
        :pagination="{
          current: section.page,
          hideOnSinglePage: true,
          pageSize,
          showSizeChanger: false,
          total: section.query.data.value?.total ?? 0,
        }"
        :scroll="{ x: section.width }"
        row-key="id"
        size="small"
        @change="goTo(section.key, $event.current)"
      >
        <template #emptyText>
          <a-empty :description="$t(section.empty)" />
        </template>
        <template #bodyCell="{ column, record }">
          <template v-if="column.dataIndex === 'source'">
            {{ $t(packageChangeLabel('source', record.source)) }}
          </template>
          <template v-else-if="column.dataIndex === 'mode'">
            {{ $t(packageChangeLabel('mode', record.mode)) }}
          </template>
          <template v-else-if="column.dataIndex === 'status'">
            <a-tag>{{ $t(packageChangeLabel('status', record.status)) }}</a-tag>
          </template>
          <template v-else-if="column.dataIndex === 'plans'">
            {{
              $t('packageChange.planPair', {
                from: record.fromPlanId,
                to: record.toPlanId,
              })
            }}
          </template>
          <template v-else-if="dateColumns.has(column.dataIndex)">
            {{ formatDate(record[column.dataIndex]) }}
          </template>
          <template v-else-if="moneyColumns.has(column.dataIndex)">
            {{ formatPackageChangeAmount(record[column.dataIndex]) }}
            <a-tag v-if="column.dataIndex === 'chargedAmount' && record.waived">
              {{ $t('packageChange.waived') }}
            </a-tag>
          </template>
          <template v-else-if="column.dataIndex === 'orderId'">
            {{
              record.orderId && record.orderId !== '0' ? record.orderId : '—'
            }}
          </template>
        </template>
      </a-table>
    </a-card>
  </div>
</template>
