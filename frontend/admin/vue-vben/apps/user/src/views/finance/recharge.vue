<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  formatUserFinanceMoney,
  normalizeRechargeAmount,
  userFinanceErrorMessage,
  userFinanceReason,
  useUserFinanceBalance,
  useUserPaymentDestinations,
  useUserRechargeAction,
} from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

import OrderList from './order-list.vue';

const auth = useUserAuth();
const balance = useUserFinanceBalance();
const wallets = useUserPaymentDestinations();
const mutation = useUserRechargeAction();
const orders = ref<InstanceType<typeof OrderList>>();
const error = ref('');
const busy = ref(false);
const balanceAmount = computed(() =>
  formatUserFinanceMoney(
    balance.data.value?.amount,
    balance.data.value?.currency,
  ),
);
const exactBalance = computed(() =>
  formatUserFinanceMoney(
    balance.data.value?.amount,
    balance.data.value?.currency,
    6,
  ),
);
let active = true;

onBeforeUnmount(() => {
  active = false;
});
watch(
  () => auth.sessionVersion,
  () => {
    error.value = '';
  },
);

const [RechargeForm, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      component: 'Select',
      componentProps: {
        'data-testid': 'user-recharge-wallet',
        optionFilterProp: 'label',
        options: [],
        placeholder: $t('finance.chooseWallet'),
        showSearch: true,
      },
      fieldName: 'walletId',
      label: $t('finance.wallet'),
      rules: 'selectRequired',
    },
    {
      component: 'Input',
      componentProps: {
        addonAfter: 'USDT',
        'data-testid': 'user-recharge-amount',
        inputmode: 'decimal',
        maxlength: 128,
        placeholder: $t('finance.amountPlaceholder'),
      },
      fieldName: 'amount',
      label: $t('finance.rechargeAmount'),
      rules: 'required',
    },
  ],
});

watch(
  wallets.data,
  (available) => {
    form.updateSchema([
      {
        componentProps: {
          options: (available ?? []).map(({ address, id, name }) => {
            const label = name || $t('finance.wallet');
            const masked = `${address.slice(0, 6)}…${address.slice(-4)}`;
            return { label: `${label} · ${masked}`, value: id };
          }),
        },
        fieldName: 'walletId',
      },
    ]);
  },
  { immediate: true },
);

async function createRecharge() {
  if (busy.value || wallets.isFetching.value || wallets.isError.value) return;
  const version = auth.sessionVersion;
  busy.value = true;
  error.value = '';
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const amount = normalizeRechargeAmount(values.amount);
    const wallet = wallets.data.value?.find(({ id }) => id === values.walletId);
    if (!amount || !wallet) {
      error.value = $t(
        amount ? 'finance.walletUnavailable' : 'finance.invalidAmount',
      );
      return;
    }
    if (!active || version !== auth.sessionVersion) return;
    const order = await mutation.mutateAsync({
      kind: 'create',
      request: { amount, walletId: wallet.id },
    });
    if (!active || version !== auth.sessionVersion) return;
    notification.success({ message: $t('finance.rechargeCreated') });
    orders.value?.open(order.id);
    void orders.value?.reload();
    void form.resetForm().catch((error_: unknown) => console.error(error_));
  } catch (error_) {
    console.error(error_);
    if (active && version === auth.sessionVersion) {
      error.value = userFinanceErrorMessage(error_, 'finance.saveFailed');
      if (
        userFinanceReason(error_, 'FINANCE_ERROR_REASON_WALLET_UNAVAILABLE')
      ) {
        void wallets.refetch();
      }
    }
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Page auto-content-height :title="$t('finance.rechargeTitle')">
    <div v-if="auth.token" class="flex min-h-full flex-col gap-4">
      <div
        class="grid items-start gap-4 lg:grid-cols-[minmax(16rem,1fr)_minmax(0,2fr)]"
      >
        <a-card
          :title="$t('finance.balance')"
          data-testid="user-finance-balance"
        >
          <template #extra>
            <a-button
              data-testid="user-finance-refresh-balance"
              :loading="balance.isFetching.value"
              type="link"
              @click="balance.refetch()"
            >
              {{ $t('finance.refresh') }}
            </a-button>
          </template>
          <a-spin v-if="balance.isPending.value" :tip="$t('finance.loading')" />
          <a-alert
            v-else-if="balance.isError.value"
            type="error"
            :message="$t('finance.balanceFailed')"
          >
            <template #action>
              <a-button @click="balance.refetch()">
                {{ $t('finance.retry') }}
              </a-button>
            </template>
          </a-alert>
          <div
            v-else
            class="break-words text-2xl font-semibold tabular-nums"
            :title="exactBalance"
          >
            {{ balanceAmount }}
          </div>
        </a-card>

        <a-card :title="$t('finance.newRecharge')">
          <template #extra>
            <a-button
              data-testid="user-finance-refresh-wallets"
              :loading="wallets.isFetching.value"
              type="link"
              @click="wallets.refetch()"
            >
              {{ $t('finance.refresh') }}
            </a-button>
          </template>
          <a-spin
            v-if="wallets.isPending.value"
            data-testid="user-wallets-loading"
            :tip="$t('finance.loading')"
          />
          <a-alert
            v-else-if="wallets.isError.value"
            data-testid="user-wallets-error"
            type="error"
            :message="$t('finance.walletsFailed')"
          >
            <template #action>
              <a-button @click="wallets.refetch()">
                {{ $t('finance.retry') }}
              </a-button>
            </template>
          </a-alert>
          <a-empty
            v-else-if="!wallets.data.value?.length"
            data-testid="user-wallets-empty"
            :description="$t('finance.noWallets')"
          />
          <div v-else class="space-y-3">
            <p class="text-muted-foreground text-sm">
              {{ $t('finance.rechargeHelp') }}
            </p>
            <RechargeForm />
            <a-alert
              v-if="error"
              data-testid="user-recharge-error"
              type="error"
              :message="error"
            />
            <a-button
              data-testid="user-recharge-create"
              :disabled="wallets.isFetching.value"
              :loading="busy"
              type="primary"
              @click="createRecharge()"
            >
              {{ $t('finance.createOrder') }}
            </a-button>
          </div>
        </a-card>
      </div>
      <OrderList :key="auth.sessionVersion" ref="orders" recharges-only />
    </div>
  </Page>
</template>
