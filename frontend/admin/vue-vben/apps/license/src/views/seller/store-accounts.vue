<script setup lang="ts">
import { ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, sellerApi, useSellerAuth } from '#/api';
import { $t } from '#/locales';

const id = ref('');
const auth = useSellerAuth();
const error = ref(false);
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    height: 'auto',
    pagerConfig: { pageSize: 10 },
    toolbarConfig: { refresh: true },
    columns: [
      ...['id', 'email', 'customerId', 'accountId', 'totpEnabled'].map(
        (field) => ({ field, title: $t(`store.${field}`), minWidth: 140 }),
      ),
      {
        field: 'operations',
        title: $t('seller.actions'),
        slots: { default: 'actions' },
      },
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
            return await sellerApi.storeAccountService.List(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                orderBy: ['-id'],
              }).toRawParams(),
            );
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
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'customerId',
      component: 'Input',
      label: $t('seller.customerId'),
      rules: 'required',
      componentProps: { 'data-testid': 'link-customer-id' },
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
    <a-card
      :title="$t('seller.store-accounts')"
      data-testid="seller-store-accounts"
    >
      <a-alert v-if="error" type="error" :message="$t('seller.failed')" />
      <Grid>
        <template #actions="{ row }">
          <a-popconfirm
            :ok-text="$t('seller.confirm')"
            :cancel-text="$t('seller.cancel')"
            v-if="auth.can('cdn:license_store_account:update')"
            :title="$t('store.linkWarning')"
            @confirm="link(row.id)"
          >
            <a-button>
              {{ $t('store.linkCustomer') }}
            </a-button>
          </a-popconfirm>
        </template>
      </Grid>
    </a-card>
    <Drawer>
      <a-alert type="warning" :message="$t('store.linkWarning')" />
      <Form />
    </Drawer>
  </Page>
</template>
