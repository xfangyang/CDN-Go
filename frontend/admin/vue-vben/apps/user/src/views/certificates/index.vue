<script setup lang="ts">
import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { myCertificateApi, useMyCertificates, useUserDates } from '#/api';
import { $t } from '#/locales';

import PackageListState from '../packages/package-list-state.vue';
import PackagePages from '../packages/package-pages.vue';
import CertificateDrawer from './certificate-drawer.vue';

const dates = useUserDates();
const page = ref(1);
const pageSize = 20;
const certificates = useMyCertificates(page, pageSize);
const error = ref('');
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: CertificateDrawer,
  onOpenChange(open) {
    if (!open) void certificates.refetch();
  },
});
const columns = [
  { dataIndex: 'name', title: $t('site.certificateName') },
  { dataIndex: 'domains', title: $t('site.domains') },
  { dataIndex: 'notAfter', title: $t('site.notAfter') },
  { dataIndex: 'status', title: $t('site.status') },
  { dataIndex: 'siteCount', title: $t('site.siteCount') },
  { dataIndex: 'action', title: $t('site.actions') },
];
function edit(id?: string) {
  drawer.setData({ id });
  drawer.open();
}
async function remove(row: Parameters<typeof myCertificateApi.remove>[0]) {
  error.value = '';
  try {
    await myCertificateApi.remove(row);
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  }
  await certificates.refetch();
}
</script>

<template>
  <Page auto-content-height :title="$t('site.certificates')">
    <a-card data-testid="user-certificates">
      <a-space class="mb-4" wrap>
        <a-button
          type="primary"
          data-testid="user-certificate-create"
          @click="edit()"
        >
          {{ $t('site.uploadCertificate') }}
        </a-button>
        <a-button
          :loading="certificates.isFetching.value"
          @click="certificates.refetch()"
        >
          {{ $t('site.refresh') }}
        </a-button>
      </a-space>
      <a-alert
        v-if="error"
        class="mb-4"
        type="error"
        :message="error"
        data-testid="user-certificates-action-error"
      />
      <PackageListState
        :empty="!certificates.data.value?.items.length"
        :empty-text="$t('site.emptyCertificates')"
        :failed="certificates.isError.value"
        :loading="certificates.isPending.value"
        test-id="user-certificates"
        @retry="certificates.refetch()"
      >
        <a-table
          row-key="id"
          :columns="columns"
          :data-source="certificates.data.value?.items ?? []"
          :pagination="false"
          :scroll="{ x: 720 }"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'domains'">
              {{ (record.domains ?? []).join(', ') }}
            </template>
            <template v-else-if="column.dataIndex === 'notAfter'">
              {{ record.notAfter ? dates.format(record.notAfter) : '' }}
            </template>
            <a-tag v-else-if="column.dataIndex === 'status'">
              {{ $t(`site.enum.${record.status}`) }}
            </a-tag>
            <a-space v-else-if="column.dataIndex === 'action'">
              <a-button type="link" @click="edit(record.id)">
                {{ $t('site.editShort') }}
              </a-button>
              <a-popconfirm
                :title="$t('site.confirmDeleteCertificate')"
                @confirm="remove(record)"
              >
                <a-button
                  type="link"
                  danger
                  :disabled="(record.siteCount ?? 0) > 0"
                >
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
        :total="certificates.data.value?.total ?? 0"
        @change="page = $event"
      />
    </a-card>
    <Drawer />
  </Page>
</template>
