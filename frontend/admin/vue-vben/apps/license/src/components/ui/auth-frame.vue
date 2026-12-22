<script setup lang="ts">
import { AuthShell } from '@vben/common-ui/auth';
import { updatePreferences, usePreferences } from '@vben/preferences';

import { toggleLocale } from '#/locales';

defineProps<{ portal: 'seller' | 'store' }>();

const { isDark } = usePreferences();
function toggleTheme() {
  updatePreferences({ theme: { mode: isDark.value ? 'light' : 'dark' } });
}
</script>
<template>
  <AuthShell
    :dark="isDark"
    :portal="portal"
    @toggle-locale="toggleLocale"
    @toggle-theme="toggleTheme"
  >
    <slot></slot>
  </AuthShell>
</template>
