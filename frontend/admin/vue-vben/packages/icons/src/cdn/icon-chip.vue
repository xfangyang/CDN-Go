<script setup lang="ts">
import type { CdnIconName, CdnTone } from './paths';

import CdnIcon from './cdn-icon.vue';
import { cdnTones } from './paths';

withDefaults(
  defineProps<{
    name: CdnIconName;
    size?: 'lg' | 'md' | 'sm';
    solid?: boolean;
    tone?: CdnTone;
  }>(),
  { size: 'md', solid: false, tone: 'blue' },
);
const glyph = { lg: 20, md: 16, sm: 14 };
</script>
<template>
  <span
    class="cdn-chip"
    :class="[`cdn-chip--${size}`, { 'cdn-chip--solid': solid }]"
    :style="{ '--tone': cdnTones[tone] }"
  >
    <CdnIcon :name="name" :size="glyph[size]" />
  </span>
</template>
<style scoped>
.cdn-chip {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  color: var(--tone);
  background: color-mix(in srgb, var(--tone) 13%, transparent);
  border-radius: 8px;
}

.cdn-chip--sm {
  width: 24px;
  height: 24px;
  border-radius: 7px;
}

.cdn-chip--lg {
  width: 40px;
  height: 40px;
  border-radius: 12px;
}

.cdn-chip--solid {
  color: #fff;
  background: var(--tone);
  box-shadow: 0 6px 14px -6px var(--tone);
}
</style>
