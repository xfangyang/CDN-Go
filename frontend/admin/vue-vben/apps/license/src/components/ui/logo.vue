<script setup lang="ts">
withDefaults(defineProps<{ size?: number }>(), { size: 32 });
</script>
<template>
  <!-- 三个节点连成一张网 / three nodes, one network -->
  <span
    class="lc-logo"
    :style="{ width: `${size}px`, height: `${size}px` }"
    aria-hidden="true"
  >
    <svg viewBox="0 0 32 32" fill="none" focusable="false">
      <path d="M9 21l7-11 7 11z" stroke="currentColor" stroke-width="1.8" />
      <circle cx="16" cy="10" r="3" fill="currentColor" />
      <circle cx="9" cy="21" r="3" fill="currentColor" />
      <circle cx="23" cy="21" r="3" fill="currentColor" />
    </svg>
  </span>
</template>
<style scoped>
.lc-logo {
  display: inline-flex;
  flex: none;
  color: #fff;
  background: linear-gradient(135deg, #1664ff, #7a5cff);
  border-radius: 28%;
}

svg {
  width: 100%;
  height: 100%;
}
</style>
