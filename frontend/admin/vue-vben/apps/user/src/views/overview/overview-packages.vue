<script setup lang="ts">
import { ref } from 'vue';

import { useMyPackages, useUserDates } from '#/api';
import { $t } from '#/locales';

// 只有有“我的套餐”菜单权限的账号才会挂载本卡片：展示最近几个套餐及到期时间。
const page = ref(1);
const packages = useMyPackages(page, 5);
const dates = useUserDates();
</script>
<template>
  <a-card :title="$t('overview.packages')" data-testid="overview-packages">
    <a-spin v-if="packages.isPending.value" :spinning="true" />
    <a-alert
      v-else-if="packages.isError.value"
      type="error"
      :message="$t('overview.cardError')"
    />
    <a-empty
      v-else-if="!packages.data.value?.items.length"
      :description="$t('overview.noPackages')"
    >
      <RouterLink to="/packages/buy">
        {{ $t('overview.buyPackage') }}
      </RouterLink>
    </a-empty>
    <template v-else>
      <a-space direction="vertical" class="w-full">
        <div
          v-for="item in packages.data.value.items"
          :key="item.id"
          class="flex justify-between gap-3"
        >
          <span>{{ item.name }}</span>
          <span>
            {{ item.expiresAt ? dates.format(item.expiresAt) : '' }}
          </span>
        </div>
      </a-space>
      <RouterLink class="mt-3 block" to="/packages/mine">
        {{ $t('overview.details') }}
      </RouterLink>
    </template>
  </a-card>
</template>
