<script setup lang="ts">
import { useRouter } from 'vue-router';

import { preferences } from '@vben/preferences';

import { sellerApi, useSellerAuth } from '#/api';
import ThemeToggle from '#/components/theme-toggle.vue';
import { $t, toggleLocale } from '#/locales';
import { sellerPages } from '#/router/navigation';

const store = useSellerAuth();
const router = useRouter();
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
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !p-4 !leading-8"
    >
      <strong>{{ $t('seller.brand') }}</strong>
      <a-space wrap>
        <RouterLink to="/" data-testid="seller-nav-public">
          {{ $t('portal.home') }}
        </RouterLink>
        <RouterLink to="/account" data-testid="seller-nav-store">
          {{ $t('store.brand') }}
        </RouterLink>
        <template v-for="{ path, module } in sellerPages" :key="path">
          <RouterLink
            v-if="store.can(`cdn:license_${module}:read`)"
            :to="`/seller/${path}`"
            active-class="font-semibold !text-primary underline underline-offset-8"
            :data-testid="`seller-nav-${path}`"
          >
            {{ $t(`seller.${path}`) }}
          </RouterLink>
        </template>
        <ThemeToggle />
        <a-button data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
        <a-button data-testid="seller-logout" @click="logout">
          {{ $t('seller.logout') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content>
      <RouterView :key="`${$route.path}:${preferences.app.locale}`" />
    </a-layout-content>
  </a-layout>
</template>
