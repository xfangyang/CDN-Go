<script setup lang="ts">
// M6-09 四层转发 (user portal).
import { Page } from '@vben/common-ui';

import { myStreamApi } from '#/api';
import { $t } from '#/locales';

import StreamPage from './stream-page.vue';
</script>

<template>
  <Page auto-content-height :title="$t('stream.title')">
    <StreamPage :api="myStreamApi" />
  </Page>
</template>
