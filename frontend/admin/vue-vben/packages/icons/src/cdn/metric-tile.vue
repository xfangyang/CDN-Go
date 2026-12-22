<script setup lang="ts">
import type { CdnIconName, CdnTone } from './paths';

import CdnIcon from './cdn-icon.vue';
import { cdnTones } from './paths';

// 淡色渐变指标卡，右下角是同一图标的水印。 / Tinted metric card with a watermark of its icon.
defineProps<{ icon: CdnIconName; tone: CdnTone }>();
</script>
<template>
  <div class="cdn-tile" :style="{ '--tone': cdnTones[tone] }">
    <span class="cdn-tile__mark">
      <CdnIcon :name="icon" :size="92" />
    </span>
    <div class="relative">
      <slot></slot>
    </div>
  </div>
</template>
<style scoped>
.cdn-tile {
  position: relative;
  min-width: 0;
  padding: 14px 16px;
  overflow: hidden;
  background:
    linear-gradient(
      135deg,
      color-mix(in srgb, var(--tone) 11%, transparent),
      color-mix(in srgb, var(--tone) 3%, transparent)
    ),
    hsl(var(--card));
  border: 1px solid color-mix(in srgb, var(--tone) 18%, transparent);
  border-radius: 12px;
}

.cdn-tile__mark {
  position: absolute;
  right: -10px;
  bottom: -14px;
  color: var(--tone);
  pointer-events: none;
  opacity: 0.1;
}
</style>
