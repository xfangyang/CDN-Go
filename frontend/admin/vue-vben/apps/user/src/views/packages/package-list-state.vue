<script setup lang="ts">
defineProps<{
  empty: boolean;
  emptyText: string;
  failed: boolean;
  loading: boolean;
  testId: string;
}>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <a-alert
    v-if="loading"
    :data-testid="`${testId}-loading`"
    :message="$t('packages.loading')"
    type="info"
  />
  <a-alert
    v-else-if="failed"
    :data-testid="`${testId}-error`"
    :message="$t('packages.loadFailed')"
    type="error"
  >
    <template #action>
      <a-button @click="$emit('retry')">{{ $t('packages.retry') }}</a-button>
    </template>
  </a-alert>
  <a-empty
    v-else-if="empty"
    :data-testid="`${testId}-empty`"
    :description="emptyText"
  />
  <slot v-else></slot>
</template>
