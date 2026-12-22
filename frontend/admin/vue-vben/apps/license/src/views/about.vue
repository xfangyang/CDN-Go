<script setup lang="ts">
import { $t } from '#/locales';
</script>

<template>
  <main class="lc-doc">
    <h1>{{ $t('portal.product') }}</h1>
    <article class="lc-sheet" data-testid="portal-about">
      <p class="lc-prose">{{ $t('portal.scope') }}</p>
      <dl class="lc-facts mt-6">
        <template
          v-for="item in ['controller', 'edge', 'licensing']"
          :key="item"
        >
          <dt>{{ $t(`portal.${item}`) }}</dt>
          <dd>{{ $t(`portal.${item}Description`) }}</dd>
        </template>
      </dl>
      <a-alert type="info" show-icon :message="$t('portal.releaseNotice')" />
    </article>
    <div class="lc-doc-links">
      <RouterLink to="/">{{ $t('store.packages') }}</RouterLink>
      <RouterLink to="/install-guide">
        {{ $t('portal.installGuide') }}
      </RouterLink>
      <RouterLink to="/account">{{ $t('store.brand') }}</RouterLink>
    </div>
  </main>
</template>
<style scoped>
.lc-doc {
  max-width: 820px;
  padding: 28px 20px 56px;
  margin: 0 auto;
}

.lc-doc h1 {
  margin: 0 0 18px;
  font-size: 30px;
  font-weight: 800;
}

.lc-doc-links {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 24px;
  margin-top: 20px;
}
</style>
