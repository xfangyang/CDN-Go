<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>

<template>
  <Page auto-content-height :title="$t('portal.about')">
    <a-card data-testid="portal-about">
      <p>{{ $t('portal.scope') }}</p>
    </a-card>
  </Page>
</template>
