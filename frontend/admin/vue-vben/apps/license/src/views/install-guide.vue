<script setup lang="ts">
import { usePublicSite } from '#/api';
import { $t } from '#/locales';

const site = usePublicSite();
</script>

<template>
  <main class="lc-doc">
    <h1>{{ $t('portal.installGuide') }}</h1>
    <article class="lc-sheet" data-testid="install-guide">
      <a-alert
        type="info"
        show-icon
        :message="$t('portal.releaseNotice')"
        class="mb-6"
      />
      <a-spin
        v-if="site.isPending.value"
        :spinning="true"
        data-testid="guide-loading"
      />
      <a-alert
        v-else-if="site.isError.value"
        type="error"
        :message="$t('portal.error')"
        data-testid="guide-error"
      >
        <template #action>
          <a-button @click="site.refetch()">
            {{ $t('portal.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-empty
        v-else-if="!site.data.value?.installationGuide"
        :description="$t('portal.guideEmpty')"
        data-testid="guide-empty"
      />
      <p
        v-else
        class="lc-prose whitespace-pre-wrap"
        data-testid="store-install-guide"
      >
        {{ site.data.value.installationGuide }}
      </p>
      <dl class="lc-facts mt-6">
        <template
          v-for="item in ['requirements', 'downloadAccess', 'verifyDownload']"
          :key="item"
        >
          <dt>{{ $t(`portal.${item}`) }}</dt>
          <dd>{{ $t(`portal.${item}Detail`) }}</dd>
        </template>
      </dl>
    </article>
    <div class="lc-doc-links">
      <RouterLink to="/account/downloads" data-testid="guide-downloads">
        {{ $t('store.downloads') }}
      </RouterLink>
      <RouterLink to="/account/orders">{{ $t('store.orders') }}</RouterLink>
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
