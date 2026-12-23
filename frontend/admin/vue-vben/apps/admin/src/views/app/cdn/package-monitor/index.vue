<script setup lang="ts">
import { Page, useVbenDrawer } from '@vben/common-ui';

import PackagePicker from '../package-usage/package-picker.vue';
import MonitorDrawer from './monitor-drawer.vue';

const [Drawer, drawer] = useVbenDrawer({ connectedComponent: MonitorDrawer });

function open(item: { id: string; name: string }) {
  drawer.setData(item);
  drawer.open();
}
</script>

<template>
  <Page auto-content-height>
    <PackagePicker
      :title="$t('packageUsage.monitorTitle')"
      :action="$t('packageUsage.monitorDetail')"
      test-id="package-monitor-grid"
      @select="open"
    />
    <Drawer />
  </Page>
</template>
