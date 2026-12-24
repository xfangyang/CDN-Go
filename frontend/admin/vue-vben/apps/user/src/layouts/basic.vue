<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { AuthShell, branding, brandName } from '@vben/common-ui/auth';
import { preferences, usePreferences } from '@vben/preferences';

import {
  fetchUserNavigation,
  useLicenseMode,
  userApi,
  useUserOverview,
} from '#/api';
import { $t, toggleLocale } from '#/locales';
import { userMenuGroups, userPageCatalog } from '#/router/catalog';
import { useUserAuth } from '#/stores/auth';
import { savedTheme, setTheme } from '#/theme';

import NavIcon from './nav-icon.vue';

const auth = useUserAuth();
const { isDark } = usePreferences();
const license = useLicenseMode();
const router = useRouter();
const route = useRoute();
// 登录相关页面用独立版式，默认浅色；用户选过深色才用深色。
const isAuthPage = computed(() => route.path.startsWith('/auth/'));
const authDark = ref(false);
watch(
  () => route.path,
  () => {
    authDark.value = savedTheme() === 'dark';
  },
  { immediate: true },
);
function toggleAuthTheme() {
  authDark.value = !authDark.value;
  setTheme(authDark.value ? 'dark' : 'light');
}
const menus = computed(() =>
  userPageCatalog.filter((item) => auth.menuKeys.includes(item.key)),
);
// 只显示有可见页面的分组；分组内保持目录里的顺序。
const groupedMenus = computed(() =>
  userMenuGroups
    .map((group) => ({
      group,
      items: menus.value.filter((item) => item.group === group),
    }))
    .filter((entry) => entry.items.length > 0),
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
// 头像取用户名首字符 / avatar initial
const overview = useUserOverview();
const displayName = computed(
  () =>
    overview.data.value?.account?.nickname ||
    overview.data.value?.account?.username ||
    '',
);
const initial = computed(() =>
  (displayName.value || '?').slice(0, 1).toUpperCase(),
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
  <!-- 两个汉字的按钮不自动加空格 -->
  <a-config-provider v-if="isAuthPage" :auto-insert-space-in-button="false">
    <AuthShell
      :dark="authDark"
      portal="user"
      @toggle-locale="toggleLocale"
      @toggle-theme="toggleAuthTheme"
    >
      <template #tools>
        <RouterLink to="/about" class="cdn-auth-tool" data-testid="nav-about">
          {{ $t('portal.about') }}
        </RouterLink>
      </template>
      <!-- 语言切换后重建页面，让写在 setup 里的文案跟着换 -->
      <RouterView :key="preferences.app.locale" />
    </AuthShell>
  </a-config-provider>
  <a-layout v-else class="min-h-screen">
    <a-layout-header
      class="!bg-card border-border sticky top-0 z-20 flex !h-14 items-center justify-between gap-3 border-b !px-5 !leading-none"
    >
      <div class="flex items-center gap-2.5">
        <img
          v-if="branding.logo"
          class="size-8 object-contain"
          :src="branding.logo"
          alt=""
        />
        <span
          v-else
          class="bg-primary flex size-8 items-center justify-center rounded-lg text-sm font-bold text-white"
          aria-hidden="true"
        >
          {{ brandName(preferences.app.locale).slice(0, 1) }}
        </span>
        <strong class="text-[15px] tracking-wide">{{
          $t('portal.brand', { name: brandName(preferences.app.locale) })
        }}</strong>
      </div>
      <div class="flex items-center gap-2">
        <RouterLink
          v-if="!auth.token"
          to="/auth/login"
          data-testid="nav-security"
          class="text-sm"
        >
          {{ $t('account.login') }}
        </RouterLink>
        <RouterLink v-slot="{ href, navigate }" to="/about" custom>
          <a
            :href="href"
            class="text-muted-foreground hover:text-foreground px-2 text-sm transition-colors"
            data-testid="nav-about"
            @click="navigate"
          >
            {{ $t('portal.about') }}
          </a>
        </RouterLink>
        <button
          type="button"
          class="text-muted-foreground hover:text-foreground hover:bg-accent flex h-8 items-center gap-1.5 rounded-md px-2.5 text-sm transition-colors"
          data-testid="toggle-theme"
          :title="$t(isDark ? 'portal.useLightTheme' : 'portal.useDarkTheme')"
          @click="setTheme(isDark ? 'light' : 'dark')"
        >
          <NavIcon :name="isDark ? 'sun' : 'moon'" />
          {{ $t(isDark ? 'portal.lightTheme' : 'portal.darkTheme') }}
        </button>
        <button
          type="button"
          class="text-muted-foreground hover:text-foreground hover:bg-accent flex h-8 items-center gap-1.5 rounded-md px-2.5 text-sm transition-colors"
          data-testid="toggle-locale"
          @click="toggleLocale"
        >
          <NavIcon name="language" />
          {{ $t('portal.language') }}
        </button>
        <template v-if="auth.token">
          <span class="bg-border mx-1 h-5 w-px" aria-hidden="true"></span>
          <span
            v-if="displayName"
            class="flex items-center gap-2 text-sm"
            data-testid="user-chip"
          >
            <span
              class="bg-primary/15 text-primary flex size-7 items-center justify-center rounded-full text-xs font-semibold"
            >
              {{ initial }}
            </span>
            <span class="hidden max-w-[160px] truncate sm:inline">{{
              displayName
            }}</span>
          </span>
          <button
            type="button"
            class="text-muted-foreground hover:text-destructive hover:bg-accent flex h-8 items-center gap-1.5 rounded-md px-2.5 text-sm transition-colors"
            data-testid="user-logout"
            @click="logout"
          >
            <NavIcon name="logout" />
            {{ $t('account.logout') }}
          </button>
        </template>
      </div>
    </a-layout-header>
    <a-layout class="md:flex-row">
      <aside
        v-if="auth.token && auth.navigationReady"
        class="bg-card border-border w-full shrink-0 border-b md:sticky md:top-14 md:h-[calc(100vh-56px)] md:w-60 md:overflow-y-auto md:border-b-0 md:border-r"
      >
        <nav
          class="flex flex-col gap-5 px-3 py-4"
          data-testid="user-navigation"
        >
          <section v-for="entry in groupedMenus" :key="entry.group">
            <div
              v-if="entry.group !== 'home'"
              class="text-muted-foreground mb-1.5 px-3 text-xs font-medium tracking-wider"
            >
              {{ $t(`portal.groups.${entry.group}`) }}
            </div>
            <div class="flex flex-col gap-0.5">
              <RouterLink
                v-for="item in entry.items"
                :key="item.key"
                :to="item.path"
                :data-testid="`nav-${item.key === 'overview' ? 'home' : item.key}`"
                :aria-current="route.path === item.path ? 'page' : undefined"
                class="flex items-center gap-2.5 rounded-md px-3 py-2 text-sm transition-colors"
                :class="
                  route.path === item.path
                    ? 'bg-primary/10 text-primary font-medium'
                    : 'text-foreground/80 hover:bg-accent hover:text-foreground'
                "
              >
                <NavIcon :name="item.key" />
                <span class="truncate">{{ $t(item.title) }}</span>
              </RouterLink>
            </div>
          </section>
        </nav>
      </aside>
      <a-layout-content class="min-w-0 flex-1 p-4 md:p-6">
        <a-alert
          v-if="auth.token && license.isError.value"
          class="mb-4"
          type="warning"
          show-icon
          :message="$t('license.statusUnavailable')"
        />
        <a-alert
          v-else-if="
            auth.token && license.data.value && !license.data.value.writable
          "
          class="mb-4"
          type="error"
          show-icon
          :message="$t('license.readOnly')"
          data-testid="user-license-banner"
        />
        <a-alert
          v-else-if="
            auth.token &&
            license.data.value?.mode === 'LICENSE_RUN_MODE_FULL_WARNING'
          "
          class="mb-4"
          type="warning"
          show-icon
          :message="$t('license.warning')"
          data-testid="user-license-banner"
        />
        <a-card
          v-if="route.meta.requiresAuth && auth.navigationError"
          data-testid="user-navigation-error"
        >
          <a-alert type="error" :message="$t('overview.navigationError')" />
          <a-button
            class="mt-3"
            data-testid="user-navigation-retry"
            @click="retryNavigation"
          >
            {{ $t('portal.retry') }}
          </a-button>
        </a-card>
        <RouterView v-else />
      </a-layout-content>
    </a-layout>
  </a-layout>
</template>
