<script setup lang="ts">
import type { CdnTone } from './paths';

import { cdnTones } from './paths';

withDefaults(defineProps<{ dot?: boolean; tone?: CdnTone }>(), {
  dot: false,
  tone: 'blue',
});
</script>
<template>
  <span class="cdn-pill" :style="{ '--tone': cdnTones[tone] }">
    <i v-if="dot" class="cdn-pill__dot"></i>
    <slot></slot>
  </span>
</template>
<style scoped>
.cdn-pill {
  display: inline-flex;
  gap: 5px;
  align-items: center;
  padding: 0 8px;
  font-size: 12px;
  line-height: 20px;
  color: var(--tone);
  white-space: nowrap;
  background: color-mix(in srgb, var(--tone) 12%, transparent);
  border-radius: 99px;
}

.cdn-pill__dot {
  width: 6px;
  height: 6px;
  background: currentcolor;
  border-radius: 50%;
}
</style>
