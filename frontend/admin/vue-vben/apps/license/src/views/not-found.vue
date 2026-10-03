<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>

<template>
  <Page auto-content-height :title="$t('portal.notFound')">
    <a-empty :description="$t('portal.notFound')" />
  </Page>
</template>
