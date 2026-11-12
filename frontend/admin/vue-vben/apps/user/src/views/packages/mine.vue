<script setup lang="ts">
import type { CheckoutTarget } from './display';

import { nextTick, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { useMyPackages, usePackageCheckout, useUserDates } from '#/api';
import { $t } from '#/locales';

import CheckoutDrawer from './checkout-drawer.vue';
import DetailsDrawer from './details-drawer.vue';
import { dnsStatus, packageStatus } from './display';
import PackageListState from './package-list-state.vue';
import PackagePages from './package-pages.vue';

const dates = useUserDates();

const page = ref(1);
const pageSize = 20;
const own = useMyPackages(page, pageSize);
const action = usePackageCheckout();
const [Details, details] = useVbenDrawer({ connectedComponent: DetailsDrawer });
const [Checkout, checkout] = useVbenDrawer({
  connectedComponent: CheckoutDrawer,
});
const columns = [
  { dataIndex: 'name', title: $t('packages.packageName') },
  { dataIndex: 'status', title: $t('packages.status') },
  { dataIndex: 'cnameFqdn', title: 'CNAME' },
  { dataIndex: 'expiresAt', title: $t('packages.expiresAt') },
  { dataIndex: 'action', title: $t('packages.actions') },
];

function open(id: string) {
  if (!id) return;
  details.setData({ id });
  details.open();
}

async function purchase(target?: CheckoutTarget) {
  await nextTick();
  checkout.setData({ target });
  checkout.open();
}
</script>

<template>
  <Page auto-content-height :title="$t('packages.mineTitle')">
    <a-card data-testid="user-my-packages">
      <a-space class="mb-4" wrap>
        <a-button :loading="own.isFetching.value" @click="own.refetch()">
          {{ $t('packages.refresh') }}
        </a-button>
        <a-button
          v-if="action.pending()"
          data-testid="user-purchase-resume"
          @click="purchase()"
        >
          {{ $t('packages.resumeCheckout') }}
        </a-button>
      </a-space>
      <PackageListState
        :empty="!own.data.value?.items.length"
        :empty-text="$t('packages.emptyMine')"
        :failed="own.isError.value"
        :loading="own.isPending.value"
        test-id="user-my-packages"
        @retry="own.refetch()"
      >
        <a-table
          row-key="id"
          :columns="columns"
          :data-source="own.data.value?.items ?? []"
          :pagination="false"
          :scroll="{ x: 680 }"
        >
          <template #bodyCell="{ column, record }">
            <a-tag v-if="column.dataIndex === 'status'">
              {{ packageStatus(record.status) }}
            </a-tag>
            <template v-else-if="column.dataIndex === 'cnameFqdn'">
              <code class="break-all">{{ record.cnameFqdn }}</code>
              <a-tag class="ml-2">{{ dnsStatus(record.dnsStatus) }}</a-tag>
            </template>
            <template v-else-if="column.dataIndex === 'expiresAt'">
              {{ record.expiresAt ? dates.format(record.expiresAt) : '' }}
            </template>
            <a-button
              v-else-if="column.dataIndex === 'action'"
              :data-testid="`user-package-open-${record.id}`"
              type="link"
              @click="open(record.id)"
            >
              {{ $t('packages.details') }}
            </a-button>
          </template>
        </a-table>
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="own.data.value?.total ?? 0"
        @change="page = $event"
      />
    </a-card>
    <Details @purchase="purchase" />
    <Checkout />
  </Page>
</template>
