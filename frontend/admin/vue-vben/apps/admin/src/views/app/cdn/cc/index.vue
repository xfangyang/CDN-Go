<script setup lang="ts">
// M7-01 CC 规则 (admin portal): system matchers, filters and rule groups.
import { Page } from '@vben/common-ui';

import { cdnCcApi } from '#/api';

import CcPage from './cc-page.vue';
</script>

<template>
  <Page auto-content-height>
    <CcPage admin :api="cdnCcApi" />
  </Page>
</template>
