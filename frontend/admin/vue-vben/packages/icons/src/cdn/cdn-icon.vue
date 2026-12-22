<script setup lang="ts">
import type { CdnIconName } from './paths';

import { cdnIconPaths } from './paths';

withDefaults(defineProps<{ name: CdnIconName; size?: number }>(), {
  size: 16,
});
</script>
<template>
  <!-- 内容只来自常量表，没有任何用户输入 / constants only, no user input -->
  <!-- eslint-disable vue/no-v-html -->
  <svg
    :width="size"
    :height="size"
    class="shrink-0"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.8"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    v-html="cdnIconPaths[name]"
  />
  <!-- eslint-enable vue/no-v-html -->
</template>
