<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { formatStoreAmount, usePublicSite, useStoreCatalog } from '#/api';
import { $t } from '#/locales';

const { data, isPending, isError, refetch } = usePublicSite();
const catalog = useStoreCatalog();
</script>

<template>
  <Page auto-content-height :title="$t('portal.title')">
    <a-space direction="vertical" class="w-full" :size="24">
      <a-alert type="info" show-icon :message="$t('store.paymentRule')" />
      <a-space>
        <RouterLink to="/account/login" data-testid="nav-account">
          {{ $t('store.brand') }}
        </RouterLink>
      </a-space>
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
          <h2 class="mb-2 text-lg font-semibold">
            {{ data.title }}
          </h2>
          <p class="mb-4 whitespace-pre-wrap">
            {{ data.description }}
          </p>
          <RouterLink to="/about">{{ $t('portal.product') }}</RouterLink>
          <RouterLink to="/install-guide" class="ml-4">
            {{ $t('portal.installGuide') }}
          </RouterLink>
          <a-button
            class="ml-4"
            data-testid="portal-refresh"
            @click="refetch()"
          >
            {{ $t('portal.refresh') }}
          </a-button>
        </section>
        <a-empty
          v-else
          data-testid="portal-empty"
          :description="$t('portal.empty')"
        />
      </a-card>
      <a-card :title="$t('store.packages')" data-testid="store-catalog">
        <a-spin
          v-if="catalog.isPending.value"
          :spinning="true"
          data-testid="catalog-loading"
        />
        <a-alert
          v-else-if="catalog.isError.value"
          type="error"
          :message="$t('seller.failed')"
          data-testid="catalog-error"
        >
          <template #action>
            <a-button @click="catalog.refetch()">
              {{ $t('seller.retry') }}
            </a-button>
          </template>
        </a-alert>
        <a-empty
          v-else-if="!catalog.data.value?.items?.length"
          :description="$t('store.unavailable')"
          data-testid="catalog-empty"
        />
        <template v-else>
          <a-card
            v-for="item in catalog.data.value?.items || []"
            :key="item.id"
            :title="item.name"
            class="mb-4"
            data-testid="catalog-package"
          >
            <a-descriptions :column="1">
              <a-descriptions-item :label="$t('store.price')">
                <a-tooltip :title="`${item.price} USDT`">
                  {{ formatStoreAmount(item.price) }} USDT
                </a-tooltip>
              </a-descriptions-item>
              <a-descriptions-item :label="$t('store.durationDays')">
                {{ item.durationDays }}
              </a-descriptions-item>
              <a-descriptions-item :label="$t('store.nodeLimit')">
                {{ item.nodeLimit }}
              </a-descriptions-item>
              <a-descriptions-item :label="$t('store.features')">
                {{ item.features?.join(', ') }}
              </a-descriptions-item>
            </a-descriptions>
            <RouterLink to="/account/purchase">
              {{ $t('store.purchase') }}
            </RouterLink>
          </a-card>
        </template>
      </a-card>
    </a-space>
  </Page>
</template>
