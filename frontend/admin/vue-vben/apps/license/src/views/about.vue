<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';
</script>

<template>
  <Page auto-content-height :title="$t('portal.product')">
    <a-card data-testid="portal-about">
      <p>{{ $t('portal.scope') }}</p>
      <a-descriptions :column="1" bordered class="my-6">
        <a-descriptions-item
          v-for="item in ['controller', 'edge', 'licensing']"
          :key="item"
          :label="$t(`portal.${item}`)"
        >
          {{ $t(`portal.${item}Description`) }}
        </a-descriptions-item>
      </a-descriptions>
      <a-alert
        type="info"
        show-icon
        :message="$t('portal.releaseNotice')"
        class="mb-6"
      />
      <a-space wrap>
        <RouterLink to="/">{{ $t('store.packages') }}</RouterLink>
        <RouterLink to="/install-guide">
          {{ $t('portal.installGuide') }}
        </RouterLink>
        <RouterLink to="/account">{{ $t('store.brand') }}</RouterLink>
      </a-space>
    </a-card>
  </Page>
</template>
