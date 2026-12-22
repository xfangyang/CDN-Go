<script setup lang="ts">
import ThemeToggle from '#/components/theme-toggle.vue';
import { $t, toggleLocale } from '#/locales';
</script>

<template>
  <a-layout class="min-h-screen">
    <a-layout-header
      class="!bg-background flex !h-auto flex-wrap items-center justify-between gap-3 !px-6 !py-3 !leading-8"
    >
      <strong>{{ $t('portal.brand') }}</strong>
      <a-space wrap>
        <RouterLink to="/account">{{ $t('store.brand') }}</RouterLink>
        <RouterLink
          to="/"
          exact-active-class="font-semibold !text-primary underline underline-offset-8"
          data-testid="nav-home"
        >
          {{ $t('portal.home') }}
        </RouterLink>
        <RouterLink
          to="/install-guide"
          active-class="font-semibold !text-primary underline underline-offset-8"
          data-testid="nav-install-guide"
        >
          {{ $t('portal.installGuide') }}
        </RouterLink>
        <RouterLink
          to="/about"
          active-class="font-semibold !text-primary underline underline-offset-8"
          data-testid="nav-about"
        >
          {{ $t('portal.about') }}
        </RouterLink>
        <ThemeToggle />
        <a-button data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
      </a-space>
    </a-layout-header>
    <a-layout-content><RouterView /></a-layout-content>
  </a-layout>
</template>
