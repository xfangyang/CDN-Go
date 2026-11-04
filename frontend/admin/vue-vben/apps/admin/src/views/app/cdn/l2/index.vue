<script setup lang="ts">
import { ref } from 'vue';

import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import ResourceGrid from './resource-grid.vue';

const tab = ref('configs');
</script>
<template>
  <Page auto-content-height>
    <a-tabs v-model:active-key="tab" class="h-full" data-testid="l2-tabs">
      <a-tab-pane key="configs" :tab="$t('l2.configs')">
        <ResourceGrid v-if="tab === 'configs'" kind="configs" />
      </a-tab-pane>
      <a-tab-pane key="conditions" :tab="$t('l2.conditions')">
        <ResourceGrid v-if="tab === 'conditions'" kind="conditions" />
      </a-tab-pane>
    </a-tabs>
  </Page>
</template>
