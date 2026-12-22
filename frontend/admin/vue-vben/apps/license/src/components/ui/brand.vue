<script setup lang="ts">
import Logo from './logo.vue';

defineProps<{ name: string; to: string }>();
</script>
<template>
  <RouterLink :to="to" class="lc-brand">
    <Logo />
    <span class="lc-brand-name">{{ name }}</span>
  </RouterLink>
</template>
<style scoped>
.lc-brand {
  display: inline-flex;
  gap: 10px;
  align-items: center;
  min-width: 0;
  color: inherit;
}

.lc-brand:hover {
  color: inherit;
}

.lc-brand-name {
  font-size: 17px;
  font-weight: 700;
  line-height: 1.3;
}
</style>
