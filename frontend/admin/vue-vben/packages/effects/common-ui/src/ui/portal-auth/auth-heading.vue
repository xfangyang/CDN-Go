<script setup lang="ts">
defineProps<{ subtitle?: string; title: string }>();
</script>
<template>
  <div class="cdn-auth-heading">
    <h1>{{ title }}</h1>
    <p v-if="subtitle">{{ subtitle }}</p>
  </div>
</template>
