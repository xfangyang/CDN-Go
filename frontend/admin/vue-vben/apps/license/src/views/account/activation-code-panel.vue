<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue';

import { formatDateTime } from '@vben/utils';

import { $t } from '#/locales';

import { groupActivationCode } from './activation-code';

// 激活码只在内存里停留到关闭为止，不写入任何存储。
const code = ref('');
const expires = ref('');
function clear() {
  code.value = '';
  expires.value = '';
}
function show(value?: string, until?: string) {
  code.value = groupActivationCode(value ?? '');
  expires.value = until ?? '';
}
onBeforeUnmount(clear);
defineExpose({ show });
</script>
<template>
  <a-modal
    :open="!!code"
    :footer="null"
    :title="$t('seller.activation_code')"
    destroy-on-close
    @cancel="clear"
  >
    <a-alert type="success" :message="$t('store.codeOnce')">
      <template #description>
        <p class="break-all font-mono" data-testid="activation-code">
          {{ code }}
        </p>
        <p>{{ expires ? formatDateTime(expires) : '' }}</p>
      </template>
    </a-alert>
  </a-modal>
</template>
