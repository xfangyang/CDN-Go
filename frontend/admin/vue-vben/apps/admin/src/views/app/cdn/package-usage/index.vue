<script setup lang="ts">
import { Page, useVbenDrawer } from '@vben/common-ui';

import HistoryDrawer from './history-drawer.vue';
import PackagePicker from './package-picker.vue';

const [Drawer, drawer] = useVbenDrawer({ connectedComponent: HistoryDrawer });

function open(item: { id: string; name: string }) {
  drawer.setData(item);
  drawer.open();
}
</script>

<template>
  <Page auto-content-height>
    <PackagePicker
      :title="$t('packageUsage.usageTitle')"
      :action="$t('packageUsage.usageTitle')"
      test-id="package-usage-grid"
      @select="open"
    />
    <Drawer />
  </Page>
</template>
