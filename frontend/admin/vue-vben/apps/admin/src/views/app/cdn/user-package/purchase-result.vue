<script setup lang="ts">
import type { CdnAdminPackagePurchaseResult } from '#/api';

import { computed } from 'vue';

import { formatDateTime } from '@vben/utils';

import { $t } from '#/locales';

import { packageDNSStatus } from './display';

const props = defineProps<{
  mode: 'assign' | 'extend';
  result: CdnAdminPackagePurchaseResult;
}>();
const sold = computed(() => props.result.package?.package);
</script>

<template>
  <div class="space-y-3" data-testid="package-purchase-result">
    <a-alert
      type="success"
      :message="$t(`package-purchase.${mode}Success`)"
      show-icon
    />
    <a-descriptions bordered size="small" :column="1">
      <a-descriptions-item :label="$t('package-purchase.soldPackage')">
        {{ sold?.name }} (#{{ sold?.id }})
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.orderNo')">
        {{ result.order?.orderNo }}
      </a-descriptions-item>
      <a-descriptions-item
        v-if="result.term?.startsAt"
        :label="$t('package-purchase.termStartsAt')"
      >
        {{ formatDateTime(result.term.startsAt) }}
      </a-descriptions-item>
      <a-descriptions-item
        v-if="sold?.expiresAt"
        :label="$t('soldPackages.expiresAt')"
      >
        <time :datetime="sold.expiresAt">
          {{ formatDateTime(sold.expiresAt) }}
        </time>
      </a-descriptions-item>
      <a-descriptions-item label="CNAME">
        <code>{{ sold?.cnameFqdn }}</code>
      </a-descriptions-item>
      <a-descriptions-item :label="$t('soldPackages.dnsStatus')">
        {{ packageDNSStatus(sold?.dnsStatus) }}
      </a-descriptions-item>
    </a-descriptions>
  </div>
</template>
