<script setup lang="ts">
import type { MyDNSAPI } from '#/api';

import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { myDNSAPIApi, useMyDNSAPIs, useUserDates } from '#/api';
import { $t } from '#/locales';

import PackageListState from '../packages/package-list-state.vue';
import PackagePages from '../packages/package-pages.vue';
import DNSAPIDrawer from './dns-api-drawer.vue';

// M6-06 / decision 0008: DNS APIs used for certificate DNS-01 validation.
const dates = useUserDates();
const page = ref(1);
const pageSize = 20;
const apis = useMyDNSAPIs(page, pageSize);
const error = ref('');
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: DNSAPIDrawer,
  onOpenChange(open) {
    if (!open) void apis.refetch();
  },
});
const columns = [
  { dataIndex: 'name', title: $t('dnsApi.name') },
  { dataIndex: 'provider', title: $t('dnsApi.providerLabel') },
  { dataIndex: 'credentialsLastFour', title: $t('dnsApi.credentials') },
  { dataIndex: 'updatedAt', title: $t('dnsApi.updatedAt') },
  { dataIndex: 'action', title: $t('site.actions') },
];
function edit(id?: string) {
  drawer.setData({ id });
  drawer.open();
}
function suffixes(row: MyDNSAPI) {
  return Object.entries(row.credentialsLastFour ?? {})
    .map(([key, value]) => `${$t(`dnsApi.field.${key}`)} ****${value}`)
    .join('，');
}
async function remove(row: MyDNSAPI) {
  error.value = '';
  try {
    await myDNSAPIApi.remove(row);
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  }
  await apis.refetch();
}
</script>

<template>
  <Page auto-content-height :title="$t('dnsApi.title')">
    <a-card data-testid="user-dns-apis">
      <a-alert class="mb-4" type="info" :message="$t('dnsApi.help')" />
      <a-space class="mb-4" wrap>
        <a-button
          type="primary"
          data-testid="user-dns-api-create"
          @click="edit()"
        >
          {{ $t('dnsApi.add') }}
        </a-button>
        <a-button :loading="apis.isFetching.value" @click="apis.refetch()">
          {{ $t('site.refresh') }}
        </a-button>
      </a-space>
      <a-alert
        v-if="error"
        class="mb-4"
        type="error"
        :message="error"
        data-testid="user-dns-apis-action-error"
      />
      <PackageListState
        :empty="!apis.data.value?.items.length"
        :empty-text="$t('dnsApi.empty')"
        :failed="apis.isError.value"
        :loading="apis.isPending.value"
        test-id="user-dns-apis"
        @retry="apis.refetch()"
      >
        <a-table
          row-key="id"
          :columns="columns"
          :data-source="apis.data.value?.items ?? []"
          :pagination="false"
          :scroll="{ x: 720 }"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'provider'">
              {{ $t(`dnsApi.provider.${record.provider}`) }}
            </template>
            <template v-else-if="column.dataIndex === 'credentialsLastFour'">
              {{ suffixes(record) }}
            </template>
            <template v-else-if="column.dataIndex === 'updatedAt'">
              {{ record.updatedAt ? dates.format(record.updatedAt) : '' }}
            </template>
            <a-space v-else-if="column.dataIndex === 'action'">
              <a-button type="link" @click="edit(record.id)">
                {{ $t('site.editShort') }}
              </a-button>
              <a-popconfirm
                :title="$t('dnsApi.confirmDelete')"
                @confirm="remove(record)"
              >
                <a-button type="link" danger>
                  {{ $t('site.delete') }}
                </a-button>
              </a-popconfirm>
            </a-space>
          </template>
        </a-table>
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="apis.data.value?.total ?? 0"
        @change="page = $event"
      />
    </a-card>
    <Drawer />
  </Page>
</template>
