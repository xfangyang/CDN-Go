<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { usePortalContent } from '#/api';
import { $t } from '#/locales';

const { data, isPending, isError, refetch } = usePortalContent();
</script>

<template>
  <Page auto-content-height :title="$t('portal.title')">
    <a-space direction="vertical" class="w-full" :size="24">
      <a-alert
        type="info"
        show-icon
        :message="$t('portal.notImplemented')"
        :description="$t('portal.scope')"
      />
      <a-card>
        <a-spin
          v-if="isPending"
          data-testid="portal-loading"
          :tip="$t('portal.loading')"
          :spinning="true"
        >
          <section class="h-24"></section>
        </a-spin>
        <section v-else-if="isError" data-testid="portal-error">
          <a-alert type="error" :message="$t('portal.error')" />
          <a-button class="mt-4" data-testid="portal-retry" @click="refetch()">
            {{ $t('portal.retry') }}
          </a-button>
        </section>
        <section v-else-if="data" data-testid="portal-success">
          <h2>{{ data.title }}</h2>
          <p>{{ data.description }}</p>
          <a-button data-testid="portal-refresh" @click="refetch()">
            {{ $t('portal.refresh') }}
          </a-button>
        </section>
        <a-empty
          v-else
          data-testid="portal-empty"
          :description="$t('portal.empty')"
        />
      </a-card>
    </a-space>
  </Page>
</template>
