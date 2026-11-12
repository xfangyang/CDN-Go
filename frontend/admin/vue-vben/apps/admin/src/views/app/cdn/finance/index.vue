<script setup lang="ts">
import { ref } from 'vue';

import { Page } from '@vben/common-ui';

import LedgerPanel from './ledger-panel.vue';
import OrderPanel from './order-panel.vue';
import ReceivablePanel from './receivable-panel.vue';
import StatisticsPanel from './statistics-panel.vue';
import WalletPanel from './wallet-panel.vue';

const tab = ref('wallets');
</script>

<template>
  <Page auto-content-height :title="$t('finance.title')">
    <a-tabs v-model:active-key="tab" destroy-inactive-tab-pane>
      <a-tab-pane key="wallets" :tab="$t('finance.wallets')">
        <WalletPanel />
      </a-tab-pane>
      <a-tab-pane key="orders" :tab="$t('finance.orders')">
        <a-tabs destroy-inactive-tab-pane size="small">
          <a-tab-pane key="order-records" :tab="$t('finance.orderRecords')">
            <OrderPanel />
          </a-tab-pane>
          <a-tab-pane key="receivables" :tab="$t('finance.receivable.tab')">
            <ReceivablePanel />
          </a-tab-pane>
        </a-tabs>
      </a-tab-pane>
      <a-tab-pane key="reviews" :tab="$t('finance.reviews')">
        <OrderPanel review-only />
      </a-tab-pane>
      <a-tab-pane key="ledger" :tab="$t('finance.ledger')">
        <LedgerPanel />
      </a-tab-pane>
      <a-tab-pane key="statistics" :tab="$t('finance.statistics')">
        <StatisticsPanel />
      </a-tab-pane>
    </a-tabs>
  </Page>
</template>
