<script setup lang="ts">
import { computed, ref } from 'vue';

import { CardTitle } from '@vben/icons/cdn';

import { useMyPackages, useUserDates } from '#/api';
import { $t } from '#/locales';

import PackageRow from './overview-package-row.vue';

// 只有有“我的套餐”菜单权限的账号才会挂载本卡片：展示最近几个套餐的流量和到期时间。
const page = ref(1);
const packages = useMyPackages(page, 5);
const dates = useUserDates();

const rows = computed(() =>
  (packages.data.value?.items ?? []).map((item) => ({
    expires: item.expiresAt ? dates.format(item.expiresAt) : '',
    item,
  })),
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
      <PackageRow
        v-for="row in rows"
        :key="row.item.id"
        :expires="row.expires"
        :item="row.item"
      />
      <RouterLink to="/packages/mine" class="text-primary text-sm">
        {{ $t('overview.details') }}
      </RouterLink>
    </template>
  </a-card>
</template>
