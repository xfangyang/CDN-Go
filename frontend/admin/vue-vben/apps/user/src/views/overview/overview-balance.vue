<script setup lang="ts">
import { computed } from 'vue';

import { IconChip } from '@vben/icons/cdn';

import { formatUserFinanceMoney, useUserFinanceBalance } from '#/api';
import { $t } from '#/locales';

// 只有有“充值/订单”菜单权限的账号才会挂载本项；读取失败如实显示，不当成 0。
const balance = useUserFinanceBalance();
const amount = computed(() =>
  formatUserFinanceMoney(
    balance.data.value?.amount,
    balance.data.value?.currency,
  ),
);
</script>
<template>
  <div data-testid="overview-balance">
    <div class="text-muted-foreground flex items-center gap-2.5 text-sm">
      <IconChip name="wallet" size="lg" solid />
      {{ $t('overview.balance') }}
    </div>
    <a-spin v-if="balance.isPending.value" :spinning="true" />
    <div v-else-if="balance.isError.value" class="text-red-500">
      {{ $t('overview.cardError') }}
    </div>
    <div v-else class="mt-2 flex flex-wrap items-baseline gap-2">
      <span class="text-2xl font-semibold tracking-tight">{{ amount }}</span>
      <RouterLink to="/finance/recharge" class="text-primary text-sm">
        {{ $t('overview.recharge') }}
      </RouterLink>
    </div>
  </div>
</template>
