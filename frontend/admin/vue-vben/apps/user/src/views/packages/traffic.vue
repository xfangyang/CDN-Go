<script setup lang="ts">
import type { CheckoutTarget } from './display';

import type { TrafficPackOffer } from '#/api';

import { computed, ref, watch } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import {
  useMyPackages,
  useOwnedTrafficPacks,
  usePackageCheckout,
  useTrafficPackOffers,
  useUserDates,
} from '#/api';
import { $t } from '#/locales';

import CheckoutDrawer from './checkout-drawer.vue';
import PackageListState from './package-list-state.vue';
import PackagePages from './package-pages.vue';

const dates = useUserDates();

const page = ref(1);
const offersPage = ref(1);
const ownedPage = ref(1);
const pageSize = 20;
const packPageSize = 10;
const selectedId = ref<string>();
const own = useMyPackages(page, pageSize);
const offers = useTrafficPackOffers(selectedId, offersPage, packPageSize);
const owned = useOwnedTrafficPacks(selectedId, ownedPage, packPageSize);
const action = usePackageCheckout();
const [Checkout, checkout] = useVbenDrawer({
  connectedComponent: CheckoutDrawer,
});
const packageChoices = computed(() =>
  (own.data.value?.items ?? []).flatMap((item) =>
    item.id ? [{ label: `${item.name} (#${item.id})`, value: item.id }] : [],
  ),
);
const offerColumns = [
  { dataIndex: 'name', title: $t('packages.pack') },
  { dataIndex: 'trafficBytes', title: $t('packages.totalBytes') },
  { dataIndex: 'validDays', title: $t('packages.validDays') },
  { dataIndex: 'price', title: $t('packages.catalogPrice') },
  { dataIndex: 'action', title: $t('packages.actions') },
];
const ownedColumns = [
  { dataIndex: 'name', title: $t('packages.pack') },
  { dataIndex: 'trafficBytes', title: $t('packages.totalBytes') },
  { dataIndex: 'remainingBytes', title: $t('packages.remainingBytes') },
  { dataIndex: 'purchasedAt', title: $t('packages.purchasedAt') },
  { dataIndex: 'expiresAt', title: $t('packages.expiresAt') },
];

// 有套餐时默认选中第一个，打开页面即可看到流量包，不必先手动选择。
watch(
  packageChoices,
  (list) => {
    if (!selectedId.value && list.length > 0) selectPackage(list[0]?.value);
  },
  { immediate: true },
);

function goTo(next: number) {
  selectPackage();
  page.value = next;
}

function selectPackage(id?: string) {
  offersPage.value = 1;
  ownedPage.value = 1;
  selectedId.value = id;
}

function purchase(pack: TrafficPackOffer) {
  const item = own.data.value?.items.find(
    (record) => record.id === selectedId.value,
  );
  if (!item?.id || !pack.id) return;
  const target: CheckoutTarget = {
    category: 'MARKETING_CATEGORY_TRAFFIC_PACK',
    choices: [
      {
        label: $t('packages.trafficChoice', {
          bytes: pack.trafficBytes ?? '0',
          days: pack.validDays ?? 0,
          name: pack.name ?? '',
        }),
        price: pack.price,
        value: pack.id,
      },
    ],
    id: item.id,
    name: item.name ?? '',
  };
  checkout.setData({ target });
  checkout.open();
}

function resume() {
  checkout.setData({});
  checkout.open();
}

function refresh() {
  void own.refetch();
  if (selectedId.value) {
    void offers.refetch();
    void owned.refetch();
  }
}
</script>

<template>
  <Page auto-content-height :title="$t('packages.trafficTitle')">
    <a-card data-testid="user-traffic-packs">
      <!-- a-space 是行内元素，单独包一层，下面的选择框才会另起一行。 -->
      <div class="mb-4">
        <a-space wrap>
          <a-button
            :loading="
              own.isFetching.value ||
              offers.isFetching.value ||
              owned.isFetching.value
            "
            @click="refresh"
          >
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
      </div>
      <PackageListState
        :empty="packageChoices.length === 0"
        :empty-text="$t('packages.emptyMine')"
        :failed="own.isError.value"
        :loading="own.isPending.value"
        test-id="user-traffic-packages"
        @retry="own.refetch()"
      >
        <a-select
          :value="selectedId"
          class="w-full sm:w-80"
          :options="packageChoices"
          :placeholder="$t('packages.selectPackage')"
          :aria-label="$t('packages.selectPackage')"
          data-testid="user-traffic-package-select"
          @update:value="selectPackage"
        />
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="own.data.value?.total ?? 0"
        @change="goTo"
      />
      <div v-if="selectedId" class="mt-6">
        <a-card size="small" :title="$t('packages.trafficOffers')">
          <PackageListState
            :empty="!offers.data.value?.items.length"
            :empty-text="$t('packages.emptyTrafficOffers')"
            :failed="offers.isError.value"
            :loading="offers.isPending.value"
            test-id="user-traffic-offers"
            @retry="offers.refetch()"
          >
            <a-table
              row-key="id"
              :columns="offerColumns"
              :data-source="offers.data.value?.items ?? []"
              :pagination="false"
              :scroll="{ x: 620 }"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.dataIndex === 'price'">
                  {{ record.price }} USDT
                </template>
                <a-button
                  v-else-if="column.dataIndex === 'action'"
                  data-testid="user-traffic-buy"
                  type="link"
                  @click="purchase(record)"
                >
                  {{ $t('packages.buyTraffic') }}
                </a-button>
              </template>
            </a-table>
          </PackageListState>
          <PackagePages
            :page="offersPage"
            :page-size="packPageSize"
            :total="offers.data.value?.total ?? 0"
            @change="offersPage = $event"
          />
        </a-card>
        <a-card class="mt-4" size="small" :title="$t('packages.ownedTraffic')">
          <PackageListState
            :empty="!owned.data.value?.items.length"
            :empty-text="$t('packages.emptyTraffic')"
            :failed="owned.isError.value"
            :loading="owned.isPending.value"
            test-id="user-traffic"
            @retry="owned.refetch()"
          >
            <a-table
              data-testid="user-traffic-owned"
              row-key="id"
              :columns="ownedColumns"
              :data-source="owned.data.value?.items ?? []"
              :pagination="false"
              :scroll="{ x: 620 }"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.dataIndex === 'remainingBytes'">
                  {{ record.remainingBytes ?? '0' }}
                </template>
                <template
                  v-else-if="
                    column.dataIndex === 'purchasedAt' ||
                    column.dataIndex === 'expiresAt'
                  "
                >
                  {{
                    record[column.dataIndex]
                      ? dates.format(record[column.dataIndex])
                      : ''
                  }}
                </template>
              </template>
            </a-table>
          </PackageListState>
          <PackagePages
            :page="ownedPage"
            :page-size="packPageSize"
            :total="owned.data.value?.total ?? 0"
            @change="ownedPage = $event"
          />
        </a-card>
      </div>
    </a-card>
    <Checkout />
  </Page>
</template>
