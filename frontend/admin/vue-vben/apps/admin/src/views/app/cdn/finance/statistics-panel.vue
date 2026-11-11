<script setup lang="ts">
import { onMounted, ref } from 'vue';

import { fetchRechargeStatisticsTimeZone } from '#/api/composables/finance';

import { reportFinanceError } from './display';
import { validStatisticsTimeZone } from './finance-fields';
import StatisticsGrid from './statistics-grid.vue';

const timeZone = ref<string>();
const loading = ref(true);
const error = ref('');

async function loadTimeZone() {
  loading.value = true;
  error.value = '';
  timeZone.value = undefined;
  try {
    const current = await fetchRechargeStatisticsTimeZone();
    timeZone.value = validStatisticsTimeZone(current.timeZone);
  } catch (error_) {
    error.value = reportFinanceError(
      error_,
      'finance.statisticsTimeZoneLoadFailed',
    );
  } finally {
    loading.value = false;
  }
}

function invalidateZone(message: string) {
  timeZone.value = undefined;
  error.value = message;
}

onMounted(loadTimeZone);
</script>

<template>
  <a-spin v-if="loading" data-testid="finance-statistics-zone-loading" />
  <a-alert
    v-else-if="error"
    class="mb-4"
    :message="error"
    type="error"
    data-testid="finance-statistics-zone-error"
  >
    <template #action>
      <a-button @click="loadTimeZone">
        {{ $t('finance.reloadStatisticsTimeZone') }}
      </a-button>
    </template>
  </a-alert>
  <template v-else-if="timeZone">
    <a-alert
      class="mb-4"
      :message="$t('finance.statisticsTimeZone', { timeZone })"
      :description="$t('finance.statisticsHelp')"
      type="info"
      data-testid="finance-statistics-zone"
    />
    <StatisticsGrid :time-zone="timeZone" @zone-invalidated="invalidateZone" />
  </template>
</template>
