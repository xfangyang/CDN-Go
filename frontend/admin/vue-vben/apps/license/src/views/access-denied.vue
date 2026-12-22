<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>
<template>
  <Page auto-content-height>
    <div class="lc-sheet">
      <a-alert
        type="error"
        show-icon
        :message="$t('portal.accessDenied')"
        data-testid="seller-access-denied"
      />
    </div>
  </Page>
</template>
