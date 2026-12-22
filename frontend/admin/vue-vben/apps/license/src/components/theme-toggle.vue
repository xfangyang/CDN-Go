<script setup lang="ts">
import { updatePreferences, usePreferences } from '@vben/preferences';

import { $t } from '#/locales';

const { isDark } = usePreferences();

function toggle() {
  updatePreferences({ theme: { mode: isDark.value ? 'light' : 'dark' } });
}
</script>
<template>
  <a-button type="text" data-testid="toggle-theme" @click="toggle">
    {{ $t(isDark ? 'portal.lightMode' : 'portal.darkMode') }}
  </a-button>
</template>
