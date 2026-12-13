<script setup lang="ts">
// M6-09 四层转发 (admin portal).
import { Page } from '@vben/common-ui';

import { cdnStreamApi } from '#/api';

import StreamPage from './stream-page.vue';
</script>

<template>
  <Page auto-content-height>
    <StreamPage admin :api="cdnStreamApi" />
  </Page>
</template>
