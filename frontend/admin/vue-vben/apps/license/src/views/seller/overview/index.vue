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
      <a-space
        v-else
        wrap
        class="mt-6 gap-8"
        data-testid="seller-overview-values"
      >
        <a-statistic
          v-for="field in [
            'customers',
            'licenses',
            'active',
            'suspended',
            'revoked',
            'bound',
          ] as const"
          :key="field"
          :title="$t(`seller.${field}`)"
          :value="query.data.value?.[field] || '0'"
        />
      </a-space>
    </a-card>
  </Page>
</template>
