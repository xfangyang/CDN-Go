<script setup lang="ts">
import { computed } from 'vue';

import { formatStoreAmount, usePublicSite, useStoreCatalog } from '#/api';
import LineIcon from '#/components/ui/line-icon.vue';
import NetworkMap from '#/components/ui/network-map.vue';
import { $t } from '#/locales';

const { data, isError, isPending, refetch } = usePublicSite();
const catalog = useStoreCatalog();
const features = [
  { icon: 'globe', key: 'cache' },
  { icon: 'shield', key: 'guard' },
  { icon: 'pulse', key: 'dns' },
  { icon: 'server', key: 'nodes' },
] as const;
// 节点数最多的套餐加重显示。 / Highlight the plan with the most nodes.
const biggest = computed(() => {
  const items = catalog.data.value?.items ?? [];
  if (items.length < 2) return;
  let best = items[0];
  for (const item of items) {
    if (Number(item.nodeLimit ?? 0) > Number(best?.nodeLimit ?? 0)) best = item;
  }
  return best?.id;
});
</script>

<template>
  <main>
    <section class="lc-hero">
      <div class="lc-hero-map"><NetworkMap /></div>
      <div class="lc-wrap lc-hero-words">
        <a-spin
          v-if="isPending"
          data-testid="portal-loading"
          :tip="$t('portal.loading')"
          :spinning="true"
        >
          <div class="h-24"></div>
        </a-spin>
        <div v-else-if="isError" data-testid="portal-error">
          <h1>{{ $t('portal.headline') }}</h1>
          <a-alert type="error" :message="$t('portal.error')" />
          <a-button class="mt-4" data-testid="portal-retry" @click="refetch()">
            {{ $t('portal.retry') }}
          </a-button>
        </div>
        <div v-else-if="data" data-testid="portal-success">
          <span class="lc-tag">{{ data.title }}</span>
          <h1>{{ $t('portal.headline') }}</h1>
          <p>{{ data.description }}</p>
          <div class="lc-actions">
            <RouterLink
              to="/account/login"
              class="lc-cta lc-cta--primary"
              data-testid="nav-account"
            >
              {{ $t('portal.buy') }}
              <LineIcon name="bolt" :size="16" />
            </RouterLink>
            <RouterLink to="/install-guide" class="lc-cta">
              {{ $t('portal.readGuide') }}
            </RouterLink>
            <a-button
              type="link"
              data-testid="portal-refresh"
              @click="refetch()"
            >
              {{ $t('portal.refresh') }}
            </a-button>
          </div>
        </div>
        <a-empty
          v-else
          data-testid="portal-empty"
          :description="$t('portal.empty')"
        />
      </div>
    </section>

    <div class="lc-wrap lc-features">
      <article v-for="item in features" :key="item.key" class="lc-card">
        <span class="lc-card-icon">
          <LineIcon :name="item.icon" :size="22" />
        </span>
        <h3>{{ $t(`portal.feature_${item.key}`) }}</h3>
        <p>{{ $t(`portal.feature_${item.key}_note`) }}</p>
      </article>
    </div>

    <section class="lc-wrap lc-shelf" data-testid="store-catalog">
      <h2>{{ $t('portal.pricing') }}</h2>
      <p class="lc-shelf-note">{{ $t('store.paymentRule') }}</p>
      <a-spin
        v-if="catalog.isPending.value"
        :spinning="true"
        data-testid="catalog-loading"
      />
      <a-alert
        v-else-if="catalog.isError.value"
        type="error"
        :message="$t('seller.failed')"
        data-testid="catalog-error"
      >
        <template #action>
          <a-button @click="catalog.refetch()">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <div v-else-if="!catalog.data.value?.items?.length" class="lc-card">
        <a-empty
          :description="$t('store.unavailable')"
          data-testid="catalog-empty"
        />
      </div>
      <div v-else class="lc-offers">
        <article
          v-for="item in catalog.data.value?.items || []"
          :key="item.id"
          class="lc-card lc-offer"
          :class="[{ 'is-biggest': item.id === biggest }]"
          data-testid="catalog-package"
        >
          <h3>
            {{ item.name }}
            <span v-if="item.id === biggest" class="lc-badge">
              {{ $t('portal.mostNodes') }}
            </span>
          </h3>
          <p class="lc-price">
            <a-tooltip :title="`${item.price} USDT`">
              <strong>{{ formatStoreAmount(item.price) }}</strong>
              <span>USDT</span>
            </a-tooltip>
          </p>
          <dl>
            <dt>{{ $t('store.durationDays') }}</dt>
            <dd>{{ item.durationDays }}</dd>
            <dt>{{ $t('store.nodeLimit') }}</dt>
            <dd>{{ item.nodeLimit }}</dd>
            <dt>{{ $t('store.features') }}</dt>
            <dd>{{ item.features?.join(', ') }}</dd>
          </dl>
          <RouterLink to="/account/purchase" class="lc-cta">
            {{ $t('store.purchase') }}
          </RouterLink>
        </article>
      </div>
    </section>
  </main>
</template>
<style scoped>
@media (max-width: 960px) {
  html .lc-hero {
    min-height: 0;
    padding-bottom: 72px;
  }

  html .lc-hero-map {
    top: auto;
    right: 0;
    bottom: 0;
    width: 100%;
    height: 240px;
    opacity: 0.35;
  }

  html .lc-hero-words {
    padding-top: 48px;
  }

  html .lc-features {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 560px) {
  html .lc-features {
    grid-template-columns: minmax(0, 1fr);
  }

  html .lc-wrap {
    padding-right: 16px;
    padding-left: 16px;
  }
}

.lc-wrap {
  max-width: 1200px;
  padding-right: 28px;
  padding-left: 28px;
  margin: 0 auto;
}

.lc-hero {
  position: relative;
  min-height: 626px;
  padding-top: 74px;
  margin-top: -74px;
}

/* 光晕与网格铺在整屏上 / glow and grid across the whole screen */
.lc-hero::before {
  position: absolute;
  inset: 0;
  content: '';
  background:
    radial-gradient(
      900px 500px at 72% 42%,
      rgb(61 123 255 / 20%),
      transparent 62%
    ),
    radial-gradient(
      600px 420px at 92% 8%,
      rgb(122 92 255 / 24%),
      transparent 65%
    ),
    linear-gradient(rgb(122 156 255 / 6%) 1px, transparent 1px),
    linear-gradient(90deg, rgb(122 156 255 / 6%) 1px, transparent 1px);
  background-size:
    auto,
    auto,
    54px 54px,
    54px 54px;
  mask-image: linear-gradient(#000 70%, transparent);
}

.lc-hero-map {
  position: absolute;
  top: 100px;
  right: 12px;
  width: min(820px, 58vw);
  height: 500px;
}

.lc-hero-words {
  position: relative;
  padding-top: 92px;
}

.lc-hero-words > * {
  max-width: 540px;
}

.lc-tag {
  display: inline-flex;
  gap: 9px;
  align-items: center;
  padding: 4px 14px 4px 11px;
  font-size: 13px;
  color: #b9c6ee;
  background: rgb(61 123 255 / 10%);
  border: 1px solid var(--lc-space-line);
  border-radius: 999px;
}

.lc-tag::before {
  width: 7px;
  height: 7px;
  content: '';
  background: #2ee6ff;
  border-radius: 50%;
  box-shadow: 0 0 12px #2ee6ff;
}

h1 {
  margin: 22px 0 20px;
  font-size: clamp(34px, 4.4vw, 54px);
  font-weight: 800;
  line-height: 1.22;
  white-space: pre-line;
}

.lc-hero-words p {
  margin: 0 0 32px;
  font-size: 17px;
  line-height: 1.85;
  color: var(--lc-space-muted);
  white-space: pre-wrap;
}

.lc-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  align-items: center;
}

.lc-actions :deep(.ant-btn.ant-btn-link) {
  color: var(--lc-space-muted) !important;
}

.lc-cta {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  justify-content: center;
  min-height: 44px;
  padding: 0 24px;
  font-weight: 600;
  color: var(--lc-space-text);
  background: rgb(255 255 255 / 4%);
  border: 1px solid var(--lc-space-line);
  border-radius: 10px;
}

.lc-cta:hover {
  color: var(--lc-space-text);
  border-color: rgb(122 156 255 / 60%);
}

.lc-cta--primary,
.is-biggest .lc-cta {
  background: linear-gradient(100deg, #3d7bff, #7a5cff);
  border-color: transparent;
  box-shadow: 0 8px 30px -8px rgb(61 123 255 / 80%);
}

.lc-card {
  padding: 24px;
  background: linear-gradient(180deg, rgb(32 48 94 / 55%), rgb(12 19 42 / 75%));
  backdrop-filter: blur(14px);
  border: 1px solid var(--lc-space-line);
  border-radius: 16px;
}

.lc-card h3 {
  margin: 0 0 8px;
  font-size: 16.5px;
  font-weight: 700;
}

.lc-features {
  position: relative;
  z-index: 2;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  max-width: 1200px;
  margin-top: -40px;
}

.lc-features p {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.75;
  color: var(--lc-space-muted);
}

.lc-card-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  margin-bottom: 16px;
  color: #2ee6ff;
  background: rgb(46 230 255 / 10%);
  border: 1px solid rgb(46 230 255 / 24%);
  border-radius: 11px;
}

.lc-shelf {
  padding-top: 84px;
  padding-bottom: 80px;
  text-align: center;
}

.lc-shelf h2 {
  margin: 0 0 8px;
  font-size: 30px;
  font-weight: 800;
}

.lc-shelf-note {
  max-width: 62ch;
  margin: 0 auto 34px;
  color: var(--lc-space-muted);
}

.lc-offers {
  display: flex;
  flex-wrap: wrap;
  gap: 22px;
  justify-content: center;
}

.lc-offer {
  display: flex;
  flex-direction: column;
  width: min(350px, 100%);
  text-align: left;
}

.lc-offer.is-biggest {
  border-color: rgb(61 123 255 / 75%);
  box-shadow: 0 22px 60px -24px rgb(61 123 255 / 80%);
}

.lc-offer h3 {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.lc-badge {
  padding: 0 8px;
  font-size: 12px;
  font-weight: 500;
  color: #2ee6ff;
  border: 1px solid rgb(46 230 255 / 38%);
  border-radius: 6px;
}

.lc-price {
  margin: 10px 0 16px;
}

.lc-price strong {
  font-size: 42px;
  font-weight: 800;
  font-variant-numeric: tabular-nums;
}

.lc-price span span {
  margin-left: 8px;
  color: var(--lc-space-muted);
}

.lc-offer dl {
  display: grid;
  flex: 1;
  grid-template-columns: max-content 1fr;
  gap: 8px 16px;
  align-content: start;
  padding-top: 16px;
  margin: 0 0 24px;
  border-top: 1px solid var(--lc-space-line);
}

.lc-offer dt {
  color: var(--lc-space-muted);
}

.lc-offer dd {
  margin: 0;
  text-align: right;
}
</style>
