<script setup lang="ts">
import type { IconName } from '#/components/ui/icons';

import { computed, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Menu } from '@vben/icons';
import { preferences } from '@vben/preferences';

import { sellerApi, usePendingOrders, useSellerAuth } from '#/api';
import ThemeToggle from '#/components/theme-toggle.vue';
import Brand from '#/components/ui/brand.vue';
import LineIcon from '#/components/ui/line-icon.vue';
import { $t, toggleLocale } from '#/locales';
import { sellerPages } from '#/router/navigation';

const store = useSellerAuth();
const router = useRouter();
const route = useRoute();
const open = ref(false);
watch(
  () => route.path,
  () => (open.value = false),
);

// 按工作内容分组；没归组的页面放进最后一组，不会丢。
const groups: [string, string[]][] = [
  ['licensing', ['overview', 'licenses', 'customers', 'templates']],
  [
    'selling',
    [
      'orders',
      'store-packages',
      'payment-wallets',
      'store-accounts',
      'store-settings',
    ],
  ],
  ['shipping', ['releases']],
  ['records', ['check-events', 'change-logs', 'permissions']],
];
const nav = computed(() => {
  const allowed = sellerPages
    .filter(({ module }) => store.can(`cdn:license_${module}:read`))
    .map(({ path }) => path);
  const grouped = new Set(groups.flatMap(([, paths]) => paths));
  return groups
    .map(([name, paths]) => ({
      name,
      paths: [
        ...paths.filter((path) => allowed.includes(path)),
        ...(name === 'records'
          ? allowed.filter((path) => !grouped.has(path))
          : []),
      ],
    }))
    .filter((group) => group.paths.length > 0);
});

const icons: Record<string, IconName> = {
  'change-logs': 'file',
  'check-events': 'pulse',
  customers: 'users',
  licenses: 'key',
  orders: 'cart',
  overview: 'home',
  'payment-wallets': 'wallet',
  permissions: 'shield',
  releases: 'up',
  'store-accounts': 'users',
  'store-packages': 'box',
  'store-settings': 'gear',
  templates: 'file',
};
// 待审订单数挂在菜单上。 / The review queue shows on its menu entry.
const pending = usePendingOrders(store.can('cdn:license_order:read'));
const waiting = computed(() => Number(pending.data.value?.total ?? 0));
const crumb = computed(() => {
  const page = route.path.split('/')[2] ?? '';
  const group = groups.find(([, paths]) => paths.includes(page))?.[0];
  return group ? { group, page } : undefined;
});

async function logout() {
  try {
    await sellerApi.sellerAuthService.Logout({});
  } catch (error) {
    console.error('[SellerLogout]', error);
  } finally {
    store.clear();
    await router.replace('/seller/login');
  }
}
</script>
<template>
  <div class="lc-console">
    <aside class="lc-rail" :class="[{ 'is-open': open }]">
      <div class="lc-rail-brand">
        <Brand :name="$t('seller.brand')" to="/seller/overview" />
      </div>
      <nav>
        <section v-for="group in nav" :key="group.name">
          <h2>{{ $t(`seller.group_${group.name}`) }}</h2>
          <RouterLink
            v-for="path in group.paths"
            :key="path"
            :to="`/seller/${path}`"
            active-class="is-current"
            :data-testid="`seller-nav-${path}`"
          >
            <LineIcon :name="icons[path] ?? 'file'" />
            <span>{{ $t(`seller.${path}`) }}</span>
            <em v-if="path === 'orders' && waiting">{{ waiting }}</em>
          </RouterLink>
        </section>
      </nav>
      <div class="lc-rail-foot">
        <RouterLink to="/" data-testid="seller-nav-public">
          {{ $t('portal.home') }}
        </RouterLink>
        <RouterLink to="/account" data-testid="seller-nav-store">
          {{ $t('store.brand') }}
        </RouterLink>
      </div>
    </aside>
    <div v-if="open" class="lc-scrim" @click="open = false"></div>
    <div class="lc-main">
      <header class="lc-bar">
        <a-button
          type="text"
          class="lc-bar-menu"
          :aria-label="$t('portal.menu')"
          :aria-expanded="open"
          @click="open = !open"
        >
          <Menu class="size-5" />
        </a-button>
        <p class="lc-crumb">
          <template v-if="crumb">
            {{ $t(`seller.group_${crumb.group}`) }} /
            <b>{{ $t(`seller.${crumb.page}`) }}</b>
          </template>
        </p>
        <ThemeToggle />
        <a-button type="text" data-testid="toggle-locale" @click="toggleLocale">
          {{ $t('portal.language') }}
        </a-button>
        <span class="lc-who">
          <i aria-hidden="true">
            {{ (store.profile?.username ?? '?').slice(0, 1).toUpperCase() }}
          </i>
          <span>{{ store.profile?.username }}</span>
        </span>
        <a-button data-testid="seller-logout" @click="logout">
          {{ $t('seller.logout') }}
        </a-button>
      </header>
      <RouterView :key="`${$route.path}:${preferences.app.locale}`" />
    </div>
  </div>
</template>
<style scoped>
@media (max-width: 960px) {
  html .lc-console {
    grid-template-columns: minmax(0, 1fr);
  }

  html .lc-rail {
    position: fixed;
    z-index: 30;
    width: 232px;
    visibility: hidden;
    transition:
      transform 0.2s ease,
      visibility 0.2s;
    transform: translateX(-100%);
  }

  html .lc-rail.is-open {
    visibility: visible;
    transform: none;
  }

  html .lc-scrim {
    position: fixed;
    inset: 0;
    z-index: 20;
    background: rgb(0 0 0 / 45%);
  }

  html .lc-bar-menu {
    display: inline-flex;
  }

  html .lc-who {
    display: none;
  }

  html .lc-bar {
    gap: 2px;
    padding: 8px 10px;
  }

  html .lc-crumb {
    overflow: hidden;
    white-space: nowrap;
    visibility: hidden;
  }
}

.lc-console {
  display: grid;
  grid-template-columns: 232px minmax(0, 1fr);
  min-height: 100vh;
  background: var(--lc-bg);
}

.lc-rail {
  position: sticky;
  top: 0;
  display: flex;
  flex-direction: column;
  height: 100vh;
  overflow-y: auto;
  background: var(--lc-panel);
  border-right: 1px solid var(--lc-line);
}

.lc-rail-brand {
  padding: 16px 18px 6px;
}

nav {
  flex: 1;
  padding: 0 12px;
}

nav h2 {
  padding: 0 12px;
  margin: 16px 0 4px;
  font-size: 12px;
  font-weight: 400;
  color: var(--lc-muted);
}

nav a {
  display: flex;
  gap: 11px;
  align-items: center;
  height: 38px;
  padding: 0 12px;
  color: var(--lc-muted);
  border-radius: 9px;
}

nav a:hover {
  color: var(--lc-text);
  background: var(--lc-wash);
}

nav a.is-current {
  font-weight: 600;
  color: #fff;
  background: linear-gradient(95deg, var(--lc-blue), var(--lc-violet));
  box-shadow: 0 8px 18px -10px var(--lc-blue);
}

nav a em {
  padding: 0 7px;
  margin-left: auto;
  font-size: 11px;
  font-style: normal;
  line-height: 17px;
  color: #fff;
  background: #f08c00;
  border-radius: 999px;
}

.lc-rail-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  padding: 14px 24px;
  border-top: 1px solid var(--lc-line);
}

.lc-rail-foot a {
  color: var(--lc-muted);
}

.lc-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

/* 页面填满顶栏以下的部分，不多出一截。 / Fill what is left under the bar. */
.lc-main > :deep(:not(header)) {
  flex: 1;
  min-height: 0;
}

.lc-bar {
  display: flex;
  gap: 8px;
  align-items: center;
  min-height: 60px;
  padding: 8px 20px;
  background: var(--lc-panel);
  border-bottom: 1px solid var(--lc-line);
}

.lc-crumb {
  flex: 1;
  margin: 0;
  color: var(--lc-muted);
}

.lc-crumb b {
  font-weight: 600;
  color: var(--lc-text);
}

.lc-who {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  margin: 0 6px;
}

.lc-who i {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  font-style: normal;
  font-weight: 700;
  color: #fff;
  background: linear-gradient(135deg, var(--lc-blue), var(--lc-cyan));
  border-radius: 50%;
}

.lc-bar-menu {
  display: none;
}
</style>
