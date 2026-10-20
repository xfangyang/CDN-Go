<script setup lang="ts">
import { computed, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { fetchUserNavigation, useLicenseMode, userApi } from '#/api';
import { $t, toggleLocale } from '#/locales';
import { userPageCatalog } from '#/router/catalog';
import { useUserAuth } from '#/stores/auth';

const auth = useUserAuth();
const license = useLicenseMode();
const router = useRouter();
const route = useRoute();
const menus = computed(() =>
  userPageCatalog.filter((item) => auth.menuKeys.includes(item.key)),
);
async function retryNavigation() {
  try {
    await fetchUserNavigation();
    await router.replace(route.fullPath);
  } catch (error) {
    console.warn('[UserNavigation]', error);
    auth.navigationError = true;
  }
}
watch(
  () => auth.token,
  (token) => {
    if (!token && route.meta.requiresAuth) void router.replace('/auth/login');
  },
);
async function logout() {
  try {
    await userApi.userAuthService.Logout({});
  } finally {
    auth.clear();
    await router.replace('/auth/login');
  }
}
</script>

<template>
  <a-layout class="min-h-screen">
    <a-layout-header
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !px-6 !py-3"
    >
      <strong>{{ $t('portal.brand') }} </strong>
      <a-space wrap>
        <a-space
          v-if="auth.token && auth.navigationReady"
          wrap
          data-testid="user-navigation"
        >
          <RouterLink
            v-for="item in menus"
            :key="item.key"
            :to="item.path"
            :data-testid="`nav-${item.key === 'overview' ? 'home' : item.key}`"
            :aria-current="route.path === item.path ? 'page' : undefined"
          >
            {{ $t(item.title) }}
          </RouterLink>
        </a-space>
        <RouterLink
          v-if="!auth.token"
          to="/auth/login"
          data-testid="nav-security"
        >
          {{ $t('account.login') }}
        </RouterLink>
        <a-button v-if="auth.token" data-testid="user-logout" @click="logout">
          {{ $t('account.logout') }}
        </a-button>
        <RouterLink v-slot="{ href, navigate }" to="/about" custom>
          <a-button :href="href" data-testid="nav-about" @click="navigate">
            {{ $t('portal.about') }}
          </a-button>
        </RouterLink>
        <a-button data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content>
      <a-alert
        v-if="auth.token && license.isError.value"
        type="warning"
        :message="$t('license.statusUnavailable')"
      />
      <a-alert
        v-else-if="
          auth.token && license.data.value && !license.data.value.writable
        "
        type="error"
        :message="$t('license.readOnly')"
        data-testid="user-license-banner"
      />
      <a-alert
        v-else-if="
          auth.token &&
          license.data.value?.mode === 'LICENSE_RUN_MODE_FULL_WARNING'
        "
        type="warning"
        :message="$t('license.warning')"
        data-testid="user-license-banner"
      />
      <a-card
        v-if="route.meta.requiresAuth && auth.navigationError"
        data-testid="user-navigation-error"
      >
        <a-alert type="error" :message="$t('overview.navigationError')" />
        <a-button data-testid="user-navigation-retry" @click="retryNavigation">
          {{ $t('portal.retry') }}
        </a-button>
      </a-card>
      <RouterView v-else />
    </a-layout-content>
  </a-layout>
</template>
