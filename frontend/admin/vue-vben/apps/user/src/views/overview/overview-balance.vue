<script setup lang="ts">
import { computed } from 'vue';

import { formatUserFinanceMoney, useUserFinanceBalance } from '#/api';
import { $t } from '#/locales';

// 只有有“充值/订单”菜单权限的账号才会挂载本卡片；读取失败如实显示，不当成 0。
const balance = useUserFinanceBalance();
const amount = computed(() =>
  formatUserFinanceMoney(
    balance.data.value?.amount,
    balance.data.value?.currency,
  ),
);
</script>
<template>
  <a-card :title="$t('overview.balance')" data-testid="overview-balance">
    <a-spin v-if="balance.isPending.value" :spinning="true" />
    <a-alert
      v-else-if="balance.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <template v-else>
      <a-typography-title :level="3">{{ amount }}</a-typography-title>
      <RouterLink to="/finance/recharge">
        {{ $t('overview.recharge') }}
      </RouterLink>
    </template>
  </a-card>
</template>
