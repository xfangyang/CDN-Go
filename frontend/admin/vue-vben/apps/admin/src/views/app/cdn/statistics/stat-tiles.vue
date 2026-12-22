<script setup lang="ts">
defineProps<{ tiles: { label: string; note?: string; value: string }[] }>();
</script>
<template>
  <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
    <a-card v-for="tile in tiles" :key="tile.label" size="small">
      <div class="text-muted-foreground text-xs">{{ tile.label }}</div>
      <div class="mt-1 text-2xl font-semibold">{{ tile.value }}</div>
      <div class="text-muted-foreground h-4 text-xs">{{ tile.note }}</div>
    </a-card>
  </div>
</template>
