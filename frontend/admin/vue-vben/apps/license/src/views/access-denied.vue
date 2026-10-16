<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>
<template>
  <Page auto-content-height>
    <a-alert
      type="error"
      show-icon
      :message="$t('portal.accessDenied')"
      data-testid="seller-access-denied"
    />
  </Page>
</template>
