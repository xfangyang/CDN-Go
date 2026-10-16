<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { usePublicSite } from '#/api';
import { $t } from '#/locales';

const site = usePublicSite();
</script>

<template>
  <Page auto-content-height :title="$t('portal.installGuide')">
    <a-card data-testid="install-guide">
      <a-alert
        type="info"
        show-icon
        :message="$t('portal.releaseNotice')"
        class="mb-6"
      />
      <a-spin
        v-if="site.isPending.value"
        :spinning="true"
        data-testid="guide-loading"
      />
      <a-alert
        v-else-if="site.isError.value"
        type="error"
        :message="$t('portal.error')"
        data-testid="guide-error"
      >
        <template #action>
          <a-button @click="site.refetch()">
            {{ $t('portal.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-empty
        v-else-if="!site.data.value?.installationGuide"
        :description="$t('portal.guideEmpty')"
        data-testid="guide-empty"
      />
      <p v-else class="whitespace-pre-wrap" data-testid="store-install-guide">
        {{ site.data.value.installationGuide }}
      </p>
      <a-descriptions :column="1" bordered class="my-6">
        <a-descriptions-item :label="$t('portal.requirements')">
          {{ $t('portal.requirementsDetail') }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('portal.downloadAccess')">
          {{ $t('portal.downloadAccessDetail') }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('portal.verifyDownload')">
          {{ $t('portal.verifyDownloadDetail') }}
        </a-descriptions-item>
      </a-descriptions>
      <a-space wrap>
        <RouterLink to="/account/downloads" data-testid="guide-downloads">
          {{ $t('store.downloads') }}
        </RouterLink>
        <RouterLink to="/account/orders">{{ $t('store.orders') }}</RouterLink>
      </a-space>
    </a-card>
  </Page>
</template>
