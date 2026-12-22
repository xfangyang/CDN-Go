<script setup lang="ts">
import { useRouter } from 'vue-router';

import { preferences } from '@vben/preferences';

import { storeApi, useStoreAuth } from '#/api';
import ThemeToggle from '#/components/theme-toggle.vue';
import TopBar from '#/components/ui/top-bar.vue';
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
  <div class="lc-account">
    <TopBar :brand="$t('store.brand')" home="/account">
      <RouterLink
        v-for="path in storePages"
        :key="path"
        :to="`/account/${path}`"
        active-class="is-current"
        :data-testid="`store-nav-${path}`"
      >
        {{ $t(`store.${path}`) }}
      </RouterLink>
      <RouterLink to="/install-guide">
        {{ $t('portal.installGuide') }}
      </RouterLink>
      <RouterLink to="/" data-testid="store-nav-public">
        {{ $t('portal.home') }}
      </RouterLink>
      <template #tools>
        <ThemeToggle />
        <a-button data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
        <a-button data-testid="store-logout" @click="logout">
          {{ $t('seller.logout') }}
        </a-button>
      </template>
    </TopBar>
    <div class="lc-account-body">
      <RouterView :key="`${$route.fullPath}:${preferences.app.locale}`" />
    </div>
  </div>
</template>
<style scoped>
.lc-account {
  min-height: 100vh;
  background: var(--lc-bg);
}

.lc-account-body {
  max-width: 1180px;
  padding: 10px 4px 40px;
  margin: 0 auto;
}
</style>
