<script setup lang="ts">
import { computed } from 'vue';

import { $t } from '#/locales';

const props = defineProps<{ uri: string }>();

// 验证器扫不了时可手动输入；密钥就是二维码里的内容，四位一组便于抄写。
const secret = computed(() =>
  (/[?&]secret=([^&]+)/.exec(props.uri)?.[1] ?? '')
    .replaceAll(/(.{4})/g, '$1 ')
    .trim(),
);
</script>
<template>
  <div class="mb-4 flex flex-col items-center gap-2">
    <!-- 固定黑码白底：跟随深色主题会生成反色二维码，多数验证器无法识别。 -->
    <a-qrcode :value="uri" :size="220" color="#000000" bg-color="#ffffff" />
    <p v-if="secret" class="m-0 text-center">
      {{ $t('seller.manualKey') }}
      <code class="block select-all break-all" data-testid="totp-manual-key">
        {{ secret }}
      </code>
    </p>
  </div>
</template>
