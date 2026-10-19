<script setup lang="ts">
import { useRouter } from 'vue-router';

import { useLicenseMode, userApi } from '#/api';
import { $t, toggleLocale } from '#/locales';
import { useUserAuth } from '#/stores/auth';

const auth = useUserAuth();
const license = useLicenseMode();
const router = useRouter();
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
      <a-space>
        <RouterLink v-if="auth.token" to="/account/logs" data-testid="nav-logs">
          {{ $t('logs.title') }}
        </RouterLink>
        <RouterLink
          v-if="auth.token"
          to="/announcements"
          data-testid="nav-announcements"
        >
          {{ $t('system.announcements') }}
        </RouterLink>
        <RouterLink v-if="auth.token" to="/messages" data-testid="nav-messages">
          {{ $t('system.messages') }}
        </RouterLink>
        <RouterLink
          v-if="auth.token"
          to="/account/subscriptions"
          data-testid="nav-subscriptions"
        >
          {{ $t('system.subscriptions') }}
        </RouterLink>
        <RouterLink
          v-if="auth.token"
          to="/account/profile"
          data-testid="nav-profile"
        >
          {{ $t('registration.profile') }}
        </RouterLink>
        <RouterLink
          :to="auth.token ? '/account/security' : '/auth/login'"
          data-testid="nav-security"
        >
          {{ $t(auth.token ? 'account.security' : 'account.login') }}
        </RouterLink>
        <a-button v-if="auth.token" data-testid="user-logout" @click="logout">
          {{ $t('account.logout') }}
        </a-button>
        <RouterLink v-slot="{ href, navigate }" to="/" custom>
          <a-button :href="href" data-testid="nav-home" @click="navigate">
            {{ $t('portal.home') }}
          </a-button>
        </RouterLink>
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
      <RouterView />
    </a-layout-content>
  </a-layout>
</template>
