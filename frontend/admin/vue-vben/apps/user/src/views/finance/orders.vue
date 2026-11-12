<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import OrderList from './order-list.vue';
</script>

<template>
  <Page auto-content-height :title="$t('finance.ordersTitle')">
    <OrderList />
  </Page>
</template>
