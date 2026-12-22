<script setup lang="ts">
import type { CdnIconName, CdnTone } from './paths';

import IconChip from './icon-chip.vue';

defineProps<{ icon: CdnIconName; tone?: CdnTone }>();
</script>
<template>
  <span class="flex items-center gap-2">
    <IconChip :name="icon" :tone="tone" />
    <span><slot></slot></span>
  </span>
</template>
