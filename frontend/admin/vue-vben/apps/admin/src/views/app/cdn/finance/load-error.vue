<script setup lang="ts">
defineProps<{ message: string }>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <a-alert
    v-if="message"
    class="mb-4"
    type="error"
    :message="message"
    data-testid="finance-load-error"
  >
    <template #action>
      <a-button @click="$emit('retry')">{{ $t('cdn.retry') }}</a-button>
    </template>
  </a-alert>
</template>
