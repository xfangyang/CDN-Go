<script setup lang="ts">
import { useRouter } from 'vue-router';

import { sellerApi, useSellerAuth } from '#/api';
import { $t, toggleLocale } from '#/locales';

const store = useSellerAuth();
const router = useRouter();
const pages = [
  ['overview', 'overview'],
  ['customers', 'customer'],
  ['templates', 'template'],
  ['licenses', 'license'],
  ['check-events', 'check_event'],
  ['change-logs', 'change_log'],
  ['permissions', 'permission'],
  ['store-settings', 'store_setting'],
  ['payment-wallets', 'payment_wallet'],
  ['store-packages', 'store_package'],
  ['store-accounts', 'store_account'],
  ['orders', 'order'],
  ['releases', 'release'],
];
async function logout() {
  try {
    await sellerApi.sellerAuthService.Logout({});
  } catch (error) {
    console.error('[SellerLogout]', error);
  } finally {
    store.clear();
    await router.replace('/seller/login');
  }
}
</script>
<template>
  <a-layout class="min-h-screen">
    <a-layout-header
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !p-4"
    >
      <strong>{{ $t('seller.brand') }}</strong>
      <a-space wrap>
        <template v-for="[path, module] in pages" :key="path">
          <RouterLink
            v-if="store.can(`cdn:license_${module}:read`)"
            :to="`/seller/${path}`"
          >
            {{ $t(`seller.${path}`) }}
          </RouterLink>
        </template>
        <a-button @click="toggleLocale">{{ $t('portal.language') }}</a-button>
        <a-button data-testid="seller-logout" @click="logout">
          {{ $t('seller.logout') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content><RouterView :key="$route.path" /></a-layout-content>
  </a-layout>
</template>
