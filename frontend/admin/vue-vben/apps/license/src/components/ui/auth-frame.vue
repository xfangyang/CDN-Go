<script setup lang="ts">
import ThemeToggle from '#/components/theme-toggle.vue';
import { $t, toggleLocale } from '#/locales';

import Logo from './logo.vue';
import NetworkMap from './network-map.vue';

defineProps<{ note: string; title: string }>();
</script>
<template>
  <div class="lc-auth">
    <aside class="lc-auth-side">
      <div class="lc-auth-map"><NetworkMap /></div>
      <RouterLink to="/" class="lc-auth-brand">
        <Logo :size="38" />
        CDN-Go
      </RouterLink>
      <div class="lc-auth-words">
        <h1>{{ title }}</h1>
        <p>{{ note }}</p>
      </div>
    </aside>
    <main class="lc-auth-main">
      <div class="lc-auth-tools">
        <ThemeToggle />
        <a-button type="text" data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
      </div>
      <div class="lc-auth-form">
        <slot></slot>
      </div>
    </main>
  </div>
</template>
<style scoped>
.lc-auth {
  display: grid;
  grid-template-columns: minmax(360px, 7fr) 5fr;
  min-height: 100vh;
}

.lc-auth-side {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 36px 48px 56px;
  overflow: hidden;
  color: var(--lc-space-text);
  background:
    radial-gradient(
      700px 460px at 60% 45%,
      rgb(61 123 255 / 22%),
      transparent 65%
    ),
    radial-gradient(
      500px 380px at 95% 5%,
      rgb(122 92 255 / 24%),
      transparent 65%
    ),
    var(--lc-space);
}

.lc-auth-side::before {
  position: absolute;
  inset: 0;
  content: '';
  background-image:
    linear-gradient(rgb(122 156 255 / 6%) 1px, transparent 1px),
    linear-gradient(90deg, rgb(122 156 255 / 6%) 1px, transparent 1px);
  background-size: 54px 54px;
}

.lc-auth-map {
  position: absolute;
  top: 50%;
  left: 4%;
  width: 92%;
  aspect-ratio: 1.66;
  pointer-events: none;
  transform: translateY(-54%);
}

.lc-auth-brand {
  position: relative;
  display: inline-flex;
  gap: 12px;
  align-items: center;
  align-self: flex-start;
  font-size: 19px;
  font-weight: 700;
  color: var(--lc-space-text);
}

.lc-auth-brand:hover {
  color: var(--lc-space-text);
}

.lc-auth-words {
  position: relative;
}

.lc-auth-words h1 {
  margin: 0 0 10px;
  font-size: 32px;
  font-weight: 700;
  line-height: 1.3;
}

.lc-auth-words p {
  max-width: 34em;
  margin: 0;
  line-height: 1.8;
  color: var(--lc-space-muted);
}

.lc-auth-main {
  display: flex;
  flex-direction: column;
  padding: 20px 24px 48px;
  background: var(--lc-panel);
}

.lc-auth-tools {
  display: flex;
  gap: 4px;
  justify-content: flex-end;
}

.lc-auth-form {
  width: min(380px, 100%);
  margin: auto;
}

@media (max-width: 860px) {
  html .lc-auth {
    grid-template-rows: auto 1fr;
    grid-template-columns: 1fr;
  }

  html .lc-auth-side {
    gap: 20px;
    padding: 24px;
  }

  html .lc-auth-map {
    display: none;
  }

  html .lc-auth-words h1 {
    font-size: 24px;
  }
}
</style>
