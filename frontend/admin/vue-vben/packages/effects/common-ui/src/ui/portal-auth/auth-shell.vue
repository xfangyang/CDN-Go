<script setup lang="ts">
import type { AuthPortal } from './types';

import { $t } from '@vben/locales';
import { preferences } from '@vben-core/preferences';

import AuthRoute from './auth-route.vue';
import { branding, brandName } from './branding';

import './auth-shell.css';

// 版式自带浅色与深色两套颜色，不依赖各端的全局主题，由调用方决定用哪一套。
// The layout carries its own light and dark colours; the caller picks one.
defineProps<{ dark: boolean; portal: AuthPortal }>();
defineEmits<{ toggleLocale: []; toggleTheme: [] }>();
</script>

<template>
  <div class="cdn-auth" :class="[`is-${portal}`, { 'is-dark': dark }]">
    <header class="cdn-auth-tools">
      <slot name="tools"></slot>
      <button
        type="button"
        class="cdn-auth-tool"
        data-testid="toggle-theme"
        @click="$emit('toggleTheme')"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path
            v-if="!dark"
            d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"
          />
          <template v-else>
            <circle cx="12" cy="12" r="3.8" />
            <path
              d="M12 2.8v2M12 19.2v2M2.8 12h2M19.2 12h2M5.5 5.5 7 7M17 17l1.5 1.5M18.5 5.5 17 7M7 17l-1.5 1.5"
            />
          </template>
        </svg>
        {{ $t(dark ? 'cdnAuth.light' : 'cdnAuth.dark') }}
      </button>
      <button
        type="button"
        class="cdn-auth-tool"
        data-testid="toggle-locale"
        @click="$emit('toggleLocale')"
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="12" r="8.5" />
          <path
            d="M3.5 12h17M12 3.5c2.6 2.4 3.6 5.3 3.6 8.5s-1 6.1-3.6 8.5c-2.6-2.4-3.6-5.3-3.6-8.5s1-6.1 3.6-8.5z"
          />
        </svg>
        {{ $t('cdnAuth.language') }}
      </button>
    </header>

    <main class="cdn-auth-main">
      <div class="cdn-auth-card">
        <aside class="cdn-auth-side">
          <div class="cdn-auth-brand">
            <img
              v-if="branding.logo"
              class="cdn-auth-logo"
              :src="branding.logo"
              alt=""
            />
            <span v-else class="cdn-auth-mark" aria-hidden="true">
              <svg viewBox="0 0 32 32">
                <path d="M9 21l7-11 7 11z" />
                <circle cx="16" cy="10" r="3" />
                <circle cx="9" cy="21" r="3" />
                <circle cx="23" cy="21" r="3" />
              </svg>
            </span>
            <strong>{{ brandName(preferences.app.locale) }}</strong>
            <span>{{ $t(`cdnAuth.${portal}.portal`) }}</span>
          </div>
          <h2>
            {{ $t(`cdnAuth.${portal}.headline1`) }}<br />
            {{ $t(`cdnAuth.${portal}.headline2`) }}
          </h2>
          <p>{{ $t(`cdnAuth.${portal}.description`) }}</p>
          <AuthRoute />
        </aside>
        <section class="cdn-auth-form">
          <slot></slot>
        </section>
      </div>
    </main>
  </div>
</template>
