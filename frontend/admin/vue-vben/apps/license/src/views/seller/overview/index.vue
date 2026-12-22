<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { useSellerOverview } from '#/api';
import { $t } from '#/locales';

const query = useSellerOverview();
</script>
<template>
  <Page auto-content-height>
    <a-card :title="$t('seller.overview')" data-testid="seller-overview">
      <a-button data-testid="seller-overview-refresh" @click="query.refetch()">
        {{ $t('seller.refresh') }}
      </a-button>
      <a-spin v-if="query.isPending.value" data-testid="seller-loading" />
      <a-alert
        v-else-if="query.isError.value"
        :message="$t('seller.failed')"
        type="error"
        data-testid="seller-error"
      >
        <template #action>
          <a-button @click="query.refetch()">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <div
        v-else
        class="mt-4 grid grid-cols-2 gap-4 md:grid-cols-3"
        data-testid="seller-overview-values"
      >
        <a-card
          v-for="field in [
            'customers',
            'licenses',
            'active',
            'suspended',
            'revoked',
            'bound',
          ] as const"
          :key="field"
          size="small"
        >
          <a-statistic
            :title="$t(`seller.${field}`)"
            :value="query.data.value?.[field] || '0'"
            :value-style="{ fontSize: '2rem', fontWeight: 600 }"
          />
        </a-card>
      </div>
    </a-card>
  </Page>
</template>
