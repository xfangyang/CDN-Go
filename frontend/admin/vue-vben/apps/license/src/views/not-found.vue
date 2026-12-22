<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>

<template>
  <Page auto-content-height>
    <div class="lc-sheet">
      <h1 class="lc-serif text-xl">{{ $t('portal.notFound') }}</h1>
      <RouterLink to="/">{{ $t('portal.home') }}</RouterLink>
    </div>
  </Page>
</template>
