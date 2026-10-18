<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';

import { fetchSystemOwners } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

defineProps<{ value?: string }>();
const emit = defineEmits<{ 'update:value': [value: string | undefined] }>();
const options = ref<{ label: string; value: string }[]>([]);
const loading = ref(false);
const error = ref(false);
let serial = 0;
async function search(text = '') {
  const version = ++serial;
  loading.value = true;
  error.value = false;
  try {
    const result = await fetchSystemOwners(text);
    if (serial === version) options.value = result;
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (serial === version) error.value = true;
  } finally {
    if (serial === version) loading.value = false;
  }
}
onMounted(() => search());
onBeforeUnmount(() => {
  serial++;
});
</script>
<template>
  <a-select
    :value="value"
    :options="options"
    :loading="loading"
    show-search
    allow-clear
    :filter-option="false"
    :placeholder="$t('system.ownerSearch')"
    @search="search"
    @update:value="emit('update:value', $event)"
  >
    <template v-if="error" #notFoundContent>
      <a-button @click="search()">{{ $t('system.retry') }} </a-button>
    </template>
  </a-select>
</template>
