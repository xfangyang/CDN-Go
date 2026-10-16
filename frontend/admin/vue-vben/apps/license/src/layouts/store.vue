<script setup lang="ts">
import { useRouter } from 'vue-router';

import { storeApi, useStoreAuth } from '#/api';
import { $t, toggleLocale } from '#/locales';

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
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !p-4"
    >
      <strong> {{ $t('store.brand') }} </strong>
      <a-space wrap>
        <RouterLink to="/"> {{ $t('portal.home') }} </RouterLink>
        <RouterLink
          v-for="path in [
            'orders',
            'licenses',
            'purchase',
            'downloads',
            'security',
          ]"
          :key="path"
          :to="`/account/${path}`"
        >
          {{ $t(`store.${path}`) }}
        </RouterLink>
        <a-button @click="toggleLocale"> {{ $t('portal.language') }} </a-button>
        <a-button data-testid="store-logout" @click="logout">
          {{ $t('seller.logout') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content>
      <RouterView :key="$route.path" />
    </a-layout-content>
  </a-layout>
</template>
