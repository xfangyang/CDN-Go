<script setup lang="ts">
import { computed } from 'vue';

import { useAntdDesignTokens } from '@vben/hooks';
import { usePreferences } from '@vben/preferences';

import { theme } from 'ant-design-vue';

import { antdLocale } from '#/locales';

const { isDark } = usePreferences();
const { tokens } = useAntdDesignTokens();
const tokenTheme = computed(() => ({
  algorithm: isDark.value ? theme.darkAlgorithm : theme.defaultAlgorithm,
  token: tokens,
}));
</script>

<template>
  <a-config-provider :locale="antdLocale" :theme="tokenTheme">
    <RouterView />
  </a-config-provider>
</template>
