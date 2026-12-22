<script setup lang="ts">
import { theme } from 'ant-design-vue';

import Brand from '#/components/ui/brand.vue';
import { $t, antdLocale, toggleLocale } from '#/locales';

// 官网固定用深空配色，不随后台的深浅色切换。 / The public site is always dark.
const spaceTheme = {
  // 不继承后台的浅色文字色，否则深底上出现深色字。 / Or light-theme text leaks in.
  inherit: false,
  algorithm: theme.darkAlgorithm,
  token: {
    borderRadius: 10,
    colorBgContainer: '#0d1530',
    colorBgElevated: '#16214a',
    colorInfo: '#4a83ff',
    colorLink: '#7fa8ff',
    colorPrimary: '#3d7bff',
    fontFamily: 'var(--lc-sans)',
  },
};
</script>

<template>
  <a-config-provider :theme="spaceTheme" :locale="antdLocale">
    <div class="lc-space lc-public">
      <header class="lc-site-bar">
        <div class="lc-site-row">
          <Brand name="CDN-Go" to="/" />
          <nav>
            <RouterLink
              to="/"
              exact-active-class="is-current"
              data-testid="nav-home"
            >
              {{ $t('portal.home') }}
            </RouterLink>
            <RouterLink
              to="/install-guide"
              active-class="is-current"
              data-testid="nav-install-guide"
            >
              {{ $t('portal.installGuide') }}
            </RouterLink>
            <RouterLink
              to="/about"
              active-class="is-current"
              data-testid="nav-about"
            >
              {{ $t('portal.about') }}
            </RouterLink>
          </nav>
          <div class="lc-site-actions">
            <a-button
              type="text"
              data-testid="toggle-locale"
              @click="toggleLocale"
            >
              {{ $t('portal.language') }}
            </a-button>
            <RouterLink to="/account" class="lc-site-button">
              {{ $t('portal.signIn') }}
            </RouterLink>
            <RouterLink
              to="/account/purchase"
              class="lc-site-button lc-site-button--primary"
            >
              {{ $t('portal.buy') }}
            </RouterLink>
          </div>
        </div>
      </header>
      <RouterView />
    </div>
  </a-config-provider>
</template>
<style scoped>
.lc-public {
  min-height: 100vh;
  overflow-x: hidden;
}

.lc-site-bar {
  position: relative;
  z-index: 3;
}

.lc-site-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 36px;
  align-items: center;
  max-width: 1200px;
  min-height: 74px;
  padding: 10px 28px;
  margin: 0 auto;
}

nav {
  display: flex;
  flex: 1;
  gap: 28px;
  white-space: nowrap;
}

nav a {
  color: var(--lc-space-muted);
}

nav a:hover,
nav a.is-current {
  color: var(--lc-space-text);
}

.lc-site-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}

.lc-site-button {
  padding: 7px 18px;
  font-weight: 600;
  color: var(--lc-space-text);
  background: rgb(255 255 255 / 4%);
  border: 1px solid var(--lc-space-line);
  border-radius: 10px;
}

.lc-site-button:hover {
  color: var(--lc-space-text);
  border-color: rgb(122 156 255 / 55%);
}

.lc-site-button--primary {
  background: linear-gradient(100deg, #3d7bff, #7a5cff);
  border-color: transparent;
  box-shadow: 0 8px 30px -8px rgb(61 123 255 / 80%);
}

@media (max-width: 760px) {
  html .lc-site-row {
    justify-content: space-between;
    padding: 10px 16px;
  }

  html nav {
    flex: none;
    order: 3;
    width: 100%;
    overflow-x: auto;
  }
}
</style>
