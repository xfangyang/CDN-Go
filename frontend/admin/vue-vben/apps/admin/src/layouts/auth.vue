<script lang="ts" setup>
import { ref } from 'vue';

import { AuthShell } from '@vben/common-ui/auth';
import { loadLocaleMessages } from '@vben/locales';
import { preferences, updatePreferences } from '@vben/preferences';

// 登录页默认浅色；只有在登录页上切换过，才记住选择并让管理端跟随。
// Sign-in pages start light. A choice made here is remembered and applied to the console.
const THEME_KEY = 'cdn-auth-theme';

function storedDark() {
  try {
    return window.localStorage.getItem(THEME_KEY) === 'dark';
  } catch (error) {
    console.warn('[AuthTheme]', error);
    return false;
  }
}

const dark = ref(storedDark());

function toggleTheme() {
  dark.value = !dark.value;
  const mode = dark.value ? 'dark' : 'light';
  try {
    window.localStorage.setItem(THEME_KEY, mode);
  } catch (error) {
    console.warn('[AuthTheme]', error);
  }
  updatePreferences({ theme: { mode } });
}

async function toggleLocale() {
  const locale = preferences.app.locale === 'zh-CN' ? 'en-US' : 'zh-CN';
  try {
    await loadLocaleMessages(locale);
    updatePreferences({ app: { locale } });
  } catch (error) {
    console.error('[AuthLocale]', error);
  }
}
</script>

<template>
  <AuthShell
    :dark="dark"
    portal="admin"
    @toggle-locale="toggleLocale"
    @toggle-theme="toggleTheme"
  >
    <!-- 语言切换后重建页面，让写在 setup 里的文案跟着换 -->
    <RouterView :key="preferences.app.locale" />
  </AuthShell>
</template>
