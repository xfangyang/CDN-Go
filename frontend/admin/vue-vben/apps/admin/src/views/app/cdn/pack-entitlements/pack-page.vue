<script setup lang="ts">
import type { PackKind } from '#/api/composables/package-entitlements';

import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import CatalogGrid from './catalog-grid.vue';
import SoldGrid from './sold-grid.vue';

defineProps<{ kind: PackKind }>();
</script>

<template>
  <Page auto-content-height :title="$t(`${kind}.title`)">
    <a-tabs>
      <a-tab-pane key="catalog" :tab="$t(`${kind}.catalog`)">
        <CatalogGrid :kind="kind" />
      </a-tab-pane>
      <a-tab-pane key="sold" :tab="$t(`${kind}.sold`)">
        <SoldGrid :kind="kind" />
      </a-tab-pane>
    </a-tabs>
  </Page>
</template>
