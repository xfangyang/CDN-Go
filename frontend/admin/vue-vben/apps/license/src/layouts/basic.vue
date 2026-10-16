<script setup lang="ts">
import { $t, toggleLocale } from '#/locales';
</script>

<template>
  <a-layout class="min-h-screen">
    <a-layout-header
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !px-6 !py-3"
    >
      <strong>{{ $t('portal.brand') }}</strong>
      <a-space>
        <RouterLink to="/account">{{ $t('store.brand') }}</RouterLink>
        <RouterLink v-slot="{ href, navigate }" to="/" custom>
          <a-button :href="href" data-testid="nav-home" @click="navigate">
            {{ $t('portal.home') }}
          </a-button>
        </RouterLink>
        <RouterLink to="/install-guide" data-testid="nav-install-guide">
          {{ $t('portal.installGuide') }}
        </RouterLink>
        <RouterLink v-slot="{ href, navigate }" to="/about" custom>
          <a-button :href="href" data-testid="nav-about" @click="navigate">
            {{ $t('portal.about') }}
          </a-button>
        </RouterLink>
        <a-button data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content><RouterView /></a-layout-content>
  </a-layout>
</template>
