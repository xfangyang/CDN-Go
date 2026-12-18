<script setup lang="ts">
// M7-09 WAF 规则库 (admin portal): global libraries every user may pick for a site.
import { Page } from '@vben/common-ui';

import { cdnWafApi } from '#/api';

import WafPage from './waf-page.vue';
</script>

<template>
  <Page auto-content-height>
    <WafPage admin :api="cdnWafApi" />
  </Page>
</template>
