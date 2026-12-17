<script setup lang="ts">
// M7-01 CC 规则 (user portal): the customer's own matchers, filters and rule groups.
import { Page } from '@vben/common-ui';

import { myCcApi } from '#/api';
import { $t } from '#/locales';

import CcPage from './cc-page.vue';
</script>

<template>
  <Page auto-content-height :title="$t('cc.title')">
    <CcPage :api="myCcApi" />
  </Page>
</template>
