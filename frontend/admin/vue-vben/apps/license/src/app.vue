<script setup lang="ts">
import { computed } from 'vue';

import { useAntdDesignTokens } from '@vben/hooks';
import { usePreferences } from '@vben/preferences';

import { theme } from 'ant-design-vue';

import { antdLocale } from '#/locales';

const { isDark } = usePreferences();
const { tokens } = useAntdDesignTokens();
// 与 styles/license.css 同一套颜色。 / Same palette as the stylesheet.
const tokenTheme = computed(() => ({
  algorithm: isDark.value ? theme.darkAlgorithm : theme.defaultAlgorithm,
  token: {
    ...tokens,
    borderRadius: 9,
    colorBgContainer: isDark.value ? '#0d1530' : '#ffffff',
    colorBgElevated: isDark.value ? '#16214a' : '#ffffff',
    colorInfo: isDark.value ? '#4a83ff' : '#1664ff',
    colorInfoBg: isDark.value ? '#12204a' : '#edf3ff',
    colorInfoBorder: isDark.value ? '#2a4186' : '#c5d8ff',
    colorLink: isDark.value ? '#7fa8ff' : '#1664ff',
    colorPrimary: isDark.value ? '#4a83ff' : '#1664ff',
    fontFamily: 'var(--lc-sans)',
  },
}));
</script>

<template>
  <a-config-provider
    :locale="antdLocale"
    :theme="tokenTheme"
    :auto-insert-space-in-button="false"
  >
    <RouterView />
  </a-config-provider>
</template>
