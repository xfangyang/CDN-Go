<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>
<template>
  <Page auto-content-height>
    <a-result
      status="403"
      :title="$t('overview.forbidden')"
      data-testid="user-forbidden"
    />
  </Page>
</template>
