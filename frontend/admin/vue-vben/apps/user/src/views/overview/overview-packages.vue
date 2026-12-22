<script setup lang="ts">
import { computed, ref } from 'vue';

import { CardTitle, StatusPill } from '@vben/icons/cdn';

import { amountText, byteAmount, useMyPackages, useUserDates } from '#/api';
import { $t } from '#/locales';

// 只有有“我的套餐”菜单权限的账号才会挂载本卡片：展示最近几个套餐的流量和到期时间。
const page = ref(1);
const packages = useMyPackages(page, 5);
const dates = useUserDates();

const rows = computed(() =>
  (packages.data.value?.items ?? []).map((item) => {
    const used = Number(item.usedBytes ?? 0);
    const quota = Number(item.snapshot?.trafficQuotaBytes ?? 0);
    return {
      expires: item.expiresAt ? dates.format(item.expiresAt) : '',
      id: item.id,
      name: item.name,
      percent: quota > 0 ? Math.min(100, Math.round((used / quota) * 100)) : 0,
      limited: quota > 0,
      quota:
        quota > 0
          ? amountText(byteAmount(quota))
          : $t('overview.unlimitedTraffic'),
      used: amountText(byteAmount(used)),
    };
  }),
);
</script>
<template>
  <a-card data-testid="overview-packages">
    <template #title>
      <CardTitle icon="box" tone="red">{{ $t('overview.packages') }}</CardTitle>
    </template>
    <a-spin v-if="packages.isPending.value" :spinning="true" />
    <a-alert
      v-else-if="packages.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <a-empty
      v-else-if="rows.length === 0"
      :description="$t('overview.noPackages')"
    >
      <RouterLink to="/packages/buy">
        {{ $t('overview.buyPackage') }}
      </RouterLink>
    </a-empty>
    <template v-else>
      <div v-for="item in rows" :key="item.id" class="mb-4">
        <div class="flex justify-between gap-3 text-sm">
          <span class="font-medium">{{ item.name }}</span>
          <StatusPill
            v-if="item.limited"
            :tone="item.percent >= 90 ? 'red' : 'blue'"
          >
            {{ item.percent }}%
          </StatusPill>
        </div>
        <div class="text-muted-foreground mt-1 flex justify-between text-xs">
          <span>{{ $t('overview.used', { value: item.used }) }}</span>
          <span>{{ item.quota }}</span>
        </div>
        <a-progress
          :percent="item.percent"
          :show-info="false"
          :status="item.percent >= 90 ? 'exception' : 'normal'"
          :stroke-color="
            item.percent >= 90 ? undefined : { from: '#1668dc', to: '#4fb0f5' }
          "
          size="small"
        />
        <div class="text-muted-foreground text-right text-xs">
          {{ item.expires }}
        </div>
      </div>
      <RouterLink to="/packages/mine" class="text-primary text-sm">
        {{ $t('overview.details') }}
      </RouterLink>
    </template>
  </a-card>
</template>
