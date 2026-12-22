<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { createStoreOrder, storeApi } from '#/api';
import PageHeader from '#/components/ui/page-header.vue';
import { $t } from '#/locales';

const busy = ref(true);
const error = ref(false);
const empty = ref(false);
const ready = ref(false);
const key = ref(crypto.randomUUID());
const route = useRoute();
const router = useRouter();
const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [],
});
async function load() {
  busy.value = true;
  error.value = false;
  ready.value = false;
  try {
    const [p, w] = await Promise.all([
      storeApi.storeCatalogService.Packages({}),
      storeApi.storeCatalogService.Wallets({}),
    ]);
    let items = p.items || [];
    if (route.query.license) {
      const l = await storeApi.storeLicenseService.Get({
        id: String(route.query.license),
      });
      items = items.filter(
        (item) =>
          item.nodeLimit === l.nodeLimit &&
          JSON.stringify([...(item.features || [])].sort()) ===
            JSON.stringify([...(l.features || [])].sort()),
      );
    }
    empty.value = items.length === 0 || !w.items?.length;
    form.setState({
      schema: [
        {
          fieldName: 'storePackageId',
          component: 'Select',
          label: $t('store.package'),
          rules: 'selectRequired',
          componentProps: {
            'data-testid': 'store-package',
            options: items.map((i) => ({
              value: i.id,
              label: `${i.name} — ${i.price} USDT / ${i.durationDays}d`,
            })),
          },
        },
        {
          fieldName: 'paymentWalletId',
          component: 'Select',
          label: $t('store.wallet'),
          rules: 'selectRequired',
          componentProps: {
            'data-testid': 'store-wallet',
            options: (w.items || []).map((i) => ({
              value: i.id,
              label: `${i.name} (${i.network}) ${i.address}`,
            })),
          },
        },
      ],
    });
    ready.value = true;
  } catch (error_) {
    console.error('[StorePurchaseLoad]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
async function submit() {
  const validation = await form.validate();
  if (!validation.valid) return;
  busy.value = true;
  error.value = false;
  try {
    const v = await form.getValues();
    await createStoreOrder(
      {
        storePackageId: v.storePackageId,
        paymentWalletId: v.paymentWalletId,
        renewLicenseId: route.query.license
          ? String(route.query.license)
          : undefined,
      },
      key.value,
    );
    notification.success({ message: $t('seller.success') });
    await router.push('/account/orders');
  } catch (error_) {
    console.error('[StorePurchase]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
onMounted(load);
</script>
<template>
  <Page auto-content-height>
    <div data-testid="store-purchase">
      <PageHeader
        :title="$t('store.purchase')"
        :note="$t('store.paymentRule')"
      />
      <div class="lc-buy">
        <div class="lc-sheet">
          <a-spin v-if="busy" :spinning="true" data-testid="purchase-loading" />
          <a-alert
            v-if="error"
            type="error"
            :message="$t('seller.failed')"
            data-testid="purchase-error"
          >
            <template #action>
              <a-button @click="load">
                {{ $t('seller.retry') }}
              </a-button>
            </template>
          </a-alert>
          <a-empty
            v-if="empty && !busy"
            :description="$t('store.unavailable')"
            data-testid="store-unavailable"
          />
          <Form v-show="ready && !empty && !busy" />
          <a-popconfirm
            :ok-text="$t('seller.confirm')"
            :cancel-text="$t('seller.cancel')"
            :title="$t('store.confirmOrder')"
            @confirm="submit"
          >
            <a-button
              type="primary"
              :loading="busy"
              :disabled="empty || !ready"
              data-testid="store-create-order"
            >
              {{ $t('store.createOrder') }}
            </a-button>
          </a-popconfirm>
        </div>
        <aside class="lc-sheet">
          <h2 class="lc-sheet-title">{{ $t('store.howTitle') }}</h2>
          <!-- 这四步有先后顺序，编号是有意义的。 -->
          <ol class="lc-steps">
            <li v-for="step in [1, 2, 3, 4]" :key="step">
              {{ $t(`store.how${step}`) }}
            </li>
          </ol>
        </aside>
      </div>
    </div>
  </Page>
</template>
<style scoped>
.lc-buy {
  display: grid;
  grid-template-columns: minmax(0, 3fr) minmax(240px, 2fr);
  gap: 16px;
  align-items: start;
}

.lc-buy .lc-sheet {
  margin: 0;
}

.lc-steps {
  padding-left: 1.3em;
  margin: 12px 0 0;
  line-height: 1.8;
  list-style: decimal;
}

.lc-steps li + li {
  margin-top: 8px;
}

@media (max-width: 860px) {
  html .lc-buy {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
