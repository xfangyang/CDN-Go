<script setup lang="ts">
import type { LogKind } from '#/api';

import { ref } from 'vue';

import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import LogDownloads from './log-downloads.vue';
import LogTable from './log-table.vue';

defineProps<{ kind: LogKind }>();
const tab = ref('search');
</script>
<template>
  <Page>
    <a-card>
      <a-tabs v-model:active-key="tab">
        <a-tab-pane key="search" :tab="$t('statistics.log.search')">
          <LogTable :kind="kind" @requested="tab = 'downloads'" />
        </a-tab-pane>
        <a-tab-pane key="downloads" :tab="$t('statistics.log.downloads')">
          <LogDownloads :active="tab === 'downloads'" />
        </a-tab-pane>
      </a-tabs>
    </a-card>
  </Page>
</template>
