<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
import { afterLoginPath } from '#/router/navigation';

const route = useRoute();
const router = useRouter();
function retry() {
  return router.replace(
    afterLoginPath(
      route.query.identity === 'seller' ? 'seller' : 'store',
      route.query.redirect,
    ),
  );
}
</script>
<template>
  <Page auto-content-height>
    <div class="lc-sheet">
      <a-alert
        type="error"
        show-icon
        :message="$t('portal.sessionError')"
        data-testid="session-error"
      >
        <template #action>
          <a-button @click="retry">{{ $t('portal.retry') }}</a-button>
        </template>
      </a-alert>
    </div>
  </Page>
</template>
