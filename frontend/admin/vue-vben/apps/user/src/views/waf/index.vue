<script setup lang="ts">
// M7-09 WAF 规则库 (user portal): the customer's own libraries.
import { Page } from '@vben/common-ui';

import { myWafApi } from '#/api';
import { $t } from '#/locales';

import WafPage from './waf-page.vue';
</script>

<template>
  <Page auto-content-height :title="$t('waf.title')">
    <WafPage :api="myWafApi" />
  </Page>
</template>
