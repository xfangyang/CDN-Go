<script setup lang="ts">
defineProps<{ note?: string; title: string }>();
</script>
<template>
  <header class="lc-page-header">
    <div>
      <h1>{{ title }}</h1>
      <p v-if="note">{{ note }}</p>
    </div>
    <div v-if="$slots.default" class="lc-page-actions">
      <slot></slot>
    </div>
  </header>
</template>
<style scoped>
.lc-page-header {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 24px;
  align-items: flex-end;
  justify-content: space-between;
  margin-bottom: 16px;
}

h1 {
  margin: 0;
  font-size: 22px;
  font-weight: 700;
  line-height: 1.3;
}

p {
  max-width: 68ch;
  margin: 4px 0 0;
  color: var(--lc-muted);
}

.lc-page-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
