<script setup lang="ts">
import { useRouter } from 'vue-router';

import { preferences } from '@vben/preferences';

import { storeApi, useStoreAuth } from '#/api';
import ThemeToggle from '#/components/theme-toggle.vue';
import { $t, toggleLocale } from '#/locales';
import { storePages } from '#/router/navigation';

const store = useStoreAuth();
const router = useRouter();
async function logout() {
  try {
    await storeApi.storeAuthService.Logout({});
  } catch (error) {
    console.error('[StoreLogout]', error);
  } finally {
    store.clear();
    await router.replace('/account/login');
  }
}
</script>
<template>
  <a-layout class="min-h-screen">
    <a-layout-header
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !p-4 !leading-8"
    >
      <strong> {{ $t('store.brand') }} </strong>
      <a-space wrap>
        <RouterLink to="/" data-testid="store-nav-public">
          {{ $t('portal.home') }}
        </RouterLink>
        <RouterLink to="/install-guide">
          {{ $t('portal.installGuide') }}
        </RouterLink>
        <RouterLink
          v-for="path in storePages"
          :key="path"
          :to="`/account/${path}`"
          active-class="font-semibold !text-primary underline underline-offset-8"
          :data-testid="`store-nav-${path}`"
        >
          {{ $t(`store.${path}`) }}
        </RouterLink>
        <ThemeToggle />
        <a-button data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
        <a-button data-testid="store-logout" @click="logout">
          {{ $t('seller.logout') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content>
      <RouterView :key="`${$route.fullPath}:${preferences.app.locale}`" />
    </a-layout-content>
  </a-layout>
</template>
