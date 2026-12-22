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
  <!-- 下拉面板按内容加宽，长选项不再被输入框宽度截断 / popups grow with their options -->
  <a-config-provider
    :dropdown-match-select-width="false"
    :locale="antdLocale"
    :theme="tokenTheme"
  >
    <RouterView />
  </a-config-provider>
</template>
