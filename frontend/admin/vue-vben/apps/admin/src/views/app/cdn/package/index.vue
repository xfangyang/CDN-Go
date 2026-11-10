<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import CatalogGrid from './catalog-grid.vue';
</script>

<template>
  <Page auto-content-height :title="$t('packages.title')">
    <a-tabs>
      <a-tab-pane key="plans" :tab="$t('packages.plans')">
        <CatalogGrid kind="plans" />
      </a-tab-pane>
      <a-tab-pane key="groups" :tab="$t('packages.groups')">
        <CatalogGrid kind="groups" />
      </a-tab-pane>
    </a-tabs>
  </Page>
</template>
