<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import CatalogGrid from './catalog-grid.vue';
import UsageGrid from './usage-grid.vue';
</script>

<template>
  <Page auto-content-height :title="$t('marketing.title')">
    <a-tabs>
      <a-tab-pane key="rules" :tab="$t('marketing.rules.title')">
        <CatalogGrid kind="rules" />
      </a-tab-pane>
      <a-tab-pane key="coupons" :tab="$t('marketing.coupons.title')">
        <CatalogGrid kind="coupons" />
      </a-tab-pane>
      <a-tab-pane key="usages" :tab="$t('marketing.usages')">
        <UsageGrid />
      </a-tab-pane>
    </a-tabs>
  </Page>
</template>
