<script setup lang="ts">
import type { UserPackageOffer } from '#/api';

import { computed, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { usePackageCheckout, usePackageOffers } from '#/api';
import { $t } from '#/locales';

import CheckoutDrawer from './checkout-drawer.vue';
import { limitLabel, offerChoices } from './display';
import PackageListState from './package-list-state.vue';
import PackagePages from './package-pages.vue';

const page = ref(1);
const pageSize = 12;
const offers = usePackageOffers(page, pageSize);
const action = usePackageCheckout();
const [Checkout, checkout] = useVbenDrawer({
  connectedComponent: CheckoutDrawer,
});
const groups = computed(() => {
  const grouped = new Map<
    string,
    { name: string; offers: UserPackageOffer[] }
  >();
  for (const offer of offers.data.value?.items ?? []) {
    const key = offer.groupId ?? '';
    let group = grouped.get(key);
    if (!group) {
      group = { name: offer.groupName ?? '', offers: [] };
      grouped.set(key, group);
    }
    group.offers.push(offer);
  }
  return grouped;
});

function purchase(offer: UserPackageOffer) {
  if (!offer.id) return;
  checkout.setData({
    target: {
      category: 'MARKETING_CATEGORY_NEW',
      choices: offerChoices(offer),
      id: offer.id,
      name: offer.name ?? '',
    },
  });
  checkout.open();
}

function resume() {
  checkout.setData({});
  checkout.open();
}
</script>

<template>
  <Page auto-content-height :title="$t('packages.buyTitle')">
    <a-card data-testid="user-package-catalog">
      <a-space class="mb-4" wrap>
        <a-button :loading="offers.isFetching.value" @click="offers.refetch()">
          {{ $t('packages.refresh') }}
        </a-button>
        <a-button
          v-if="action.pending()"
          data-testid="user-purchase-resume"
          @click="resume"
        >
          {{ $t('packages.resumeCheckout') }}
        </a-button>
      </a-space>
      <PackageListState
        :empty="groups.size === 0"
        :empty-text="$t('packages.emptyOffers')"
        :failed="offers.isError.value"
        :loading="offers.isPending.value"
        test-id="user-package-catalog"
        @retry="offers.refetch()"
      >
        <section v-for="[id, group] of groups" :key="id" class="mb-6">
          <h2 class="mb-3 text-base font-semibold">{{ group.name }}</h2>
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            <a-card
              v-for="offer in group.offers"
              :key="offer.id"
              :title="offer.name"
              size="small"
              :data-testid="`user-package-offer-${offer.id}`"
            >
              <p
                v-if="offer.description"
                class="text-muted-foreground mb-3 break-words"
              >
                {{ offer.description }}
              </p>
              <a-descriptions size="small" :column="1">
                <a-descriptions-item :label="$t('packages.baseQuota')">
                  {{ limitLabel(offer.trafficQuotaBytes) }}
                </a-descriptions-item>
                <a-descriptions-item
                  v-for="option in offerChoices(offer)"
                  :key="option.value"
                  :label="option.label"
                >
                  {{ option.price }} USDT
                </a-descriptions-item>
              </a-descriptions>
              <a-button
                v-if="offerChoices(offer).length > 0"
                data-testid="user-package-buy"
                type="primary"
                @click="purchase(offer)"
              >
                {{ $t('packages.buy') }}
              </a-button>
            </a-card>
          </div>
        </section>
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="offers.data.value?.total ?? 0"
        @change="page = $event"
      />
    </a-card>
    <Checkout @saved="offers.refetch()" />
  </Page>
</template>
