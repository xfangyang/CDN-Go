<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{ page: number; pageSize: number; total: number }>();
const emit = defineEmits<{ change: [page: number] }>();
const pages = computed(() =>
  Math.max(1, Math.ceil(props.total / props.pageSize)),
);
</script>

<template>
  <a-space v-if="pages > 1 || page > 1" class="mt-4">
    <a-button :disabled="page <= 1" @click="emit('change', page - 1)">
      {{ $t('packages.previous') }}
    </a-button>
    <span>{{ $t('packages.page', { page, pages }) }}</span>
    <a-button :disabled="page >= pages" @click="emit('change', page + 1)">
      {{ $t('packages.next') }}
    </a-button>
  </a-space>
</template>
