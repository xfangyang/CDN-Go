<script setup lang="ts">
import { ref } from 'vue';

import { $t } from '#/locales';

import { readLogo } from './logo-file';

const logo = defineModel<string>({ required: true });
const error = ref('');

async function choose(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file) return;
  error.value = '';
  try {
    logo.value = await readLogo(file);
  } catch (error_) {
    console.warn('[LogoUpload]', error_);
    error.value = $t('system.logoInvalid');
  }
}
</script>

<template>
  <div class="mb-4 flex flex-col gap-2" data-testid="setting-logo">
    <span>{{ $t('system.fields.logo') }}</span>
    <div class="flex flex-wrap items-center gap-3">
      <img
        v-if="logo"
        class="border-border size-16 rounded-md border object-contain p-1"
        :src="logo"
        :alt="$t('system.fields.logo')"
        data-testid="setting-logo-preview"
      />
      <input
        type="file"
        accept="image/png,image/jpeg,image/webp"
        :aria-label="$t('system.logoChoose')"
        data-testid="setting-logo-file"
        @change="choose"
      />
      <a-button v-if="logo" data-testid="setting-logo-clear" @click="logo = ''">
        {{ $t('system.logoClear') }}
      </a-button>
    </div>
    <span class="text-muted-foreground text-xs">
      {{ $t('system.logoHint') }}
    </span>
    <a-alert v-if="error" type="error" :message="error" />
  </div>
</template>
