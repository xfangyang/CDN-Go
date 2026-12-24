<script setup lang="ts">
import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCustomerOptions,
  PaginationQuery,
  sellerApi,
  useSellerAuth,
} from '#/api';
import PageHeader from '#/components/ui/page-header.vue';
import { $t } from '#/locales';

import { actionColumn, columnWidth } from '../columns';
import { formatCell } from './format';

const id = ref('');
const auth = useSellerAuth();
const error = ref(false);
const empty = ref(false);
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    pagerConfig: { pageSize: 10 },
    columns: [
      ...['id', 'email', 'customerId', 'accountId', 'totpEnabled'].map(
        (field) => ({
          field,
          title: $t(`store.${field}`),
          minWidth: columnWidth(field),
          formatter: ({ cellValue }: { cellValue: unknown }) =>
            formatCell(field, cellValue),
        }),
      ),
      actionColumn(160),
    ],
    proxyConfig: {
      ajax: {
        query: async ({
          page,
        }: {
          page: { currentPage: number; pageSize: number };
        }) => {
          error.value = false;
          try {
            const result = await sellerApi.storeAccountService.List(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                orderBy: ['-id'],
              }).toRawParams(),
            );
            empty.value = !result.items?.length;
            return result;
          } catch (error_) {
            console.error('[StoreAccounts]', error_);
            error.value = true;
            throw error_;
          }
        },
      },
    },
  },
});
const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'customerId',
      component: 'EntitySelect',
      label: $t('seller.pickCustomer'),
      rules: 'selectRequired',
      componentProps: {
        load: fetchCustomerOptions,
        'data-testid': 'link-customer-id',
      },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  title: $t('store.linkCustomer'),
  onConfirm: async () => {
    const validation = await form.validate();
    if (!validation.valid) return;
    drawer.setState({ confirmLoading: true });
    try {
      const v = await form.getValues();
      await sellerApi.storeAccountService.LinkCustomer({
        id: id.value,
        customerId: v.customerId,
      });
      await drawer.close();
      await grid.reload();
      notification.success({ message: $t('seller.success') });
    } catch (error_) {
      console.error('[StoreLinkCustomer]', error_);
      notification.error({ message: $t('seller.failed') });
    } finally {
      drawer.setState({ confirmLoading: false });
    }
  },
});
async function link(account: string) {
  id.value = account;
  drawer.open();
  await form.resetForm();
}
</script>
<template>
  <Page auto-content-height>
    <div data-testid="seller-store-accounts">
      <PageHeader
        :title="$t('seller.store-accounts')"
        :note="$t('seller.note_store-accounts')"
      >
        <a-button data-testid="seller-refresh" @click="grid.reload()">
          {{ $t('seller.refresh') }}
        </a-button>
      </PageHeader>
      <div class="lc-sheet">
        <a-alert
          v-if="error"
          type="error"
          :message="$t('seller.failed')"
          data-testid="seller-error"
        >
          <template #action>
            <a-button @click="grid.reload()">
              {{ $t('seller.retry') }}
            </a-button>
          </template>
        </a-alert>
        <Grid>
          <template #empty>
            <a-empty
              v-if="empty && !error"
              :description="$t('seller.empty')"
              data-testid="seller-empty"
            />
          </template>
          <template #actions="{ row }">
            <a-popconfirm
              :ok-text="$t('seller.confirm')"
              :cancel-text="$t('seller.cancel')"
              v-if="auth.can('cdn:license_store_account:update')"
              :title="$t('store.linkWarning')"
              @confirm="link(row.id)"
            >
              <a-button class="lc-row-action" size="small">
                {{ $t('store.linkCustomer') }}
              </a-button>
            </a-popconfirm>
          </template>
        </Grid>
      </div>
    </div>
    <Drawer>
      <a-alert type="warning" :message="$t('store.linkWarning')" class="mb-4" />
      <Form />
    </Drawer>
  </Page>
</template>
